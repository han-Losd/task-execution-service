package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"todo/runner"
	"todo/service"
	"todo/store"
)

const tasksFilePath = "data/tasks.json"
const serveLockFilePath = "data/serve.lock"

type serveLock struct {
	path string
}

func newCLIService() *service.Service {
	return service.NewTaskService(store.NewFileStore(tasksFilePath), nil)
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

	if err := taskService.RecoverTasks(); err != nil {
		return fmt.Errorf("recover tasks: %w", err)
	}

	executor.Start(ctx)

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

	defer func() {
		executor.Stop()
		eventWG.Wait()
	}()

	if err := taskService.ResumeQueuedTasks(); err != nil {
		return fmt.Errorf("resume queued tasks: %w", err)
	}

	<-ctx.Done()
	return nil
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
