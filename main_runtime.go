package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"todo/app"
	"todo/runner"
	"todo/server"
	"todo/service"
	"todo/store"
	"todo/task"
)

const tasksFilePath = "data/tasks.json"
const serveLockFilePath = "data/serve.lock"
const defaultServerAddr = "127.0.0.1:8080"
const pendingDispatchPollInterval = 300 * time.Millisecond
const pendingDispatchTimeout = 6 * time.Second

type serveLock struct {
	path string
}

func controlListenAddr() string {
	if addr := os.Getenv("TODO_SERVER_ADDR"); addr != "" {
		return addr
	}

	return defaultServerAddr
}

func controlBaseURL() string {
	return "http://" + controlListenAddr()
}

func runServe(parent context.Context) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	lock, err := acquireServeLock(serveLockFilePath)
	if err != nil {
		return err
	}
	defer lock.Release()

	taskService, executor := newServeRuntime()
	apiApp := app.New(taskService)
	httpServer := &http.Server{
		Addr:    controlListenAddr(),
		Handler: server.New(apiApp),
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "http shutdown error: %v\n", err)
		}
	}()

	if err := taskService.RecoverTasks(); err != nil {
		return fmt.Errorf("recover tasks: %w", err)
	}

	executor.Start(ctx)
	defer executor.Stop()

	var eventWG sync.WaitGroup
	eventWG.Add(1)
	go func() {
		defer eventWG.Done()
		for event := range executor.Events() {
			if err := taskService.HandleEvent(event); err != nil {
				fmt.Fprintf(os.Stderr, "handle event error: %v\n", err)
			}
		}
	}()
	defer eventWG.Wait()

	serverErrCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErrCh <- err
		}
	}()

	go pollPendingTasks(ctx, taskService)

	if err := taskService.ResumePendingTasks(); err != nil {
		return fmt.Errorf("resume pending tasks: %w", err)
	}

	select {
	case <-ctx.Done():
		return nil
	case err := <-serverErrCh:
		return fmt.Errorf("serve http: %w", err)
	}
}

func acquireServeLock(path string) (*serveLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("create serve lock dir: %w", err)
	}

	lockFile, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("serve already running: lock file exists at %s", path)
		}
		return nil, fmt.Errorf("create serve lock: %w", err)
	}

	if _, err := fmt.Fprintf(lockFile, "%d\n", os.Getpid()); err != nil {
		_ = lockFile.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("write serve lock: %w", err)
	}

	if err := lockFile.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("close serve lock: %w", err)
	}

	return &serveLock{path: path}, nil
}

func (l *serveLock) Release() error {
	if l == nil || l.path == "" {
		return nil
	}

	if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
		return err
	}

	return nil
}

func newServeRuntime() (*service.Service, *service.Executor) {
	fileStore := store.NewFileStore(tasksFilePath)
	commandRunner := runner.NewShellRunner()
	executor := service.NewExecutor(1, 10, commandRunner)
	taskService := service.NewTaskService(fileStore, executor)
	return taskService, executor
}

func pollPendingTasks(ctx context.Context, taskService *service.Service) {
	ticker := time.NewTicker(pendingDispatchPollInterval)
	defer ticker.Stop()

	pendingSince := make(map[int]time.Time)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tasks, err := taskService.ListTasks()
			if err != nil {
				fmt.Fprintf(os.Stderr, "pending poll error: %v\n", err)
				continue
			}

			now := time.Now()
			activePending := make(map[int]struct{})

			for _, current := range tasks {
				if current.Status != task.StatusPending {
					delete(pendingSince, current.ID)
					continue
				}

				activePending[current.ID] = struct{}{}
				if _, ok := pendingSince[current.ID]; !ok {
					pendingSince[current.ID] = now
				}

				if now.Sub(pendingSince[current.ID]) >= pendingDispatchTimeout {
					if _, err := taskService.FailPendingTask(current.ID, "dispatch timed out waiting for executor queue"); err != nil {
						fmt.Fprintf(os.Stderr, "pending timeout error: %v\n", err)
					}
					delete(pendingSince, current.ID)
					continue
				}

				_, _, err := taskService.DispatchPendingTask(current.ID)
				if err != nil {
					fmt.Fprintf(os.Stderr, "pending dispatch error: %v\n", err)
				}
			}

			for id := range pendingSince {
				if _, ok := activePending[id]; !ok {
					delete(pendingSince, id)
				}
			}
		}
	}
}
