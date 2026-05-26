package main

import (
	"context"
	"fmt"
	"log/slog"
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
)

type serveLock struct {
	path string
}

type pendingDispatcher struct {
	taskService *service.Service
	cfg         Config
	logger      *slog.Logger

	enqueueCh chan int
}

func runServe(parent context.Context, cfg Config) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := newRuntimeLogger()

	lock, err := acquireServeLock(cfg.ServeLockFilePath)
	if err != nil {
		return err
	}
	defer lock.Release()

	taskService, executor := newServeRuntime(cfg)
	apiApp := app.New(taskService)
	httpServer := &http.Server{
		Addr:    cfg.ServerAddr,
		Handler: server.New(apiApp),
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil && err != http.ErrServerClosed {
			logger.Error("http shutdown failed", "error", err)
		}
	}()

	logger.Info(
		"service starting",
		"server_addr", cfg.ServerAddr,
		"tasks_file", cfg.TasksFilePath,
		"worker_count", cfg.WorkerCount,
		"queue_size", cfg.QueueSize,
		"task_timeout", cfg.TaskTimeout,
		"pending_dispatch_retry_interval", cfg.PendingDispatchPollInterval,
		"pending_dispatch_timeout", cfg.PendingDispatchTimeout,
	)

	logger.Info("recovering interrupted tasks")
	if err := taskService.RecoverTasks(); err != nil {
		return fmt.Errorf("recover tasks: %w", err)
	}
	logger.Info("recovered interrupted tasks")

	executor.Start(ctx)
	defer executor.Stop()
	logger.Info("executor started")

	dispatcher := newPendingDispatcher(taskService, cfg, logger)
	taskService.SetPendingDispatchNotifier(dispatcher.Enqueue)

	var eventWG sync.WaitGroup
	eventWG.Add(1)
	go func() {
		defer eventWG.Done()
		for event := range executor.Events() {
			if err := taskService.HandleEvent(event); err != nil {
				logger.Error("executor event handling failed", "event_type", event.Type, "task_id", event.TaskID, "error", err)
			}
		}
	}()
	defer eventWG.Wait()

	go dispatcher.Run(ctx)

	serverErrCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErrCh <- err
		}
	}()
	logger.Info("http server listening", "server_addr", cfg.ServerAddr)

	logger.Info("resuming pending tasks")
	if err := taskService.ResumePendingTasks(); err != nil {
		return fmt.Errorf("resume pending tasks: %w", err)
	}
	logger.Info("resumed pending tasks")

	select {
	case <-ctx.Done():
		logger.Info("service stopping", "reason", "signal received")
		return nil
	case err := <-serverErrCh:
		logger.Error("http server stopped unexpectedly", "error", err)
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

func newServeRuntime(cfg Config) (*service.Service, *service.Executor) {
	fileStore := store.NewFileStore(cfg.TasksFilePath)
	commandRunner := runner.NewShellRunner()
	executor := service.NewExecutor(cfg.WorkerCount, cfg.QueueSize, commandRunner)
	executor.SetTaskTimeout(cfg.TaskTimeout)
	taskService := service.NewTaskService(fileStore, executor)
	return taskService, executor
}

func newPendingDispatcher(taskService *service.Service, cfg Config, logger *slog.Logger) *pendingDispatcher {
	return &pendingDispatcher{
		taskService: taskService,
		cfg:         cfg,
		logger:      logger,
		enqueueCh:   make(chan int, max(cfg.QueueSize*2, 16)),
	}
}

func (d *pendingDispatcher) Enqueue(taskID int) {
	d.enqueueCh <- taskID
}

func (d *pendingDispatcher) Run(ctx context.Context) {
	queue := make([]int, 0)
	queued := make(map[int]struct{})
	firstQueuedAt := make(map[int]time.Time)
	var currentID int
	var retryTimer *time.Timer
	var retryCh <-chan time.Time

	stopTimer := func() {
		if retryTimer == nil {
			return
		}
		if !retryTimer.Stop() {
			select {
			case <-retryTimer.C:
			default:
			}
		}
		retryCh = nil
	}

	for {
		if currentID == 0 && len(queue) > 0 {
			currentID = queue[0]
			queue = queue[1:]
		}

		if currentID != 0 {
			currentTaskID := currentID
			current, dispatchResult, err := d.taskService.DispatchPendingTask(currentTaskID)
			switch {
			case err == nil && dispatchResult == service.DispatchQueued:
				delete(queued, currentTaskID)
				delete(firstQueuedAt, currentTaskID)
				currentID = 0
				stopTimer()
				continue
			case err == nil && dispatchResult == service.DispatchFailed:
				delete(queued, currentTaskID)
				delete(firstQueuedAt, currentTaskID)
				currentID = 0
				stopTimer()
				d.logger.Warn("pending task dispatch failed permanently", "task_id", currentTaskID, "status", current.Status, "error", current.ErrorMsg)
				continue
			case err == nil && dispatchResult == service.DispatchPending:
				if _, ok := firstQueuedAt[currentTaskID]; !ok {
					firstQueuedAt[currentTaskID] = time.Now()
				}
				if time.Since(firstQueuedAt[currentTaskID]) >= d.cfg.PendingDispatchTimeout {
					if _, failErr := d.taskService.FailPendingTask(currentTaskID, "dispatch timed out waiting for executor queue"); failErr != nil {
						d.logger.Error("pending timeout handling failed", "task_id", currentTaskID, "error", failErr)
					} else {
						d.logger.Warn("pending task timed out waiting for dispatch", "task_id", currentTaskID, "timeout", d.cfg.PendingDispatchTimeout)
					}
					delete(queued, currentTaskID)
					delete(firstQueuedAt, currentTaskID)
					currentID = 0
					stopTimer()
					continue
				}
				if retryTimer == nil {
					retryTimer = time.NewTimer(d.cfg.PendingDispatchPollInterval)
				} else {
					retryTimer.Reset(d.cfg.PendingDispatchPollInterval)
				}
				retryCh = retryTimer.C
			default:
				if service.IsCode(err, service.ErrConflict) || service.IsCode(err, service.ErrNotFound) {
					d.logger.Warn("dropping stale pending dispatch request", "task_id", currentTaskID, "error", err)
					delete(queued, currentTaskID)
					delete(firstQueuedAt, currentTaskID)
					currentID = 0
					stopTimer()
					continue
				}
				if _, failErr := d.taskService.FailPendingTask(currentTaskID, fmt.Sprintf("dispatch failed: %v", err)); failErr != nil {
					d.logger.Error("pending task fatal dispatch handling failed", "task_id", currentTaskID, "dispatch_error", err, "error", failErr)
				} else {
					d.logger.Error("pending task dispatch failed permanently", "task_id", currentTaskID, "error", err)
				}
				delete(queued, currentTaskID)
				delete(firstQueuedAt, currentTaskID)
				currentID = 0
				stopTimer()
				continue
			}
		}

		select {
		case <-ctx.Done():
			stopTimer()
			return
		case taskID := <-d.enqueueCh:
			if taskID == 0 {
				continue
			}
			if _, ok := queued[taskID]; ok || taskID == currentID {
				continue
			}
			queued[taskID] = struct{}{}
			queue = append(queue, taskID)
		case <-retryCh:
			retryCh = nil
		}
	}
}

func newRuntimeLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, nil))
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
