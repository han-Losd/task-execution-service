package runtime

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"todo/app"
	"todo/observability"
	"todo/runner"
	"todo/server"
	"todo/service"
	"todo/store"
)

type Config struct {
	StoreBackend                string
	ServerAddr                  string
	TasksFilePath               string
	ServeLockFilePath           string
	MySQLDriver                 string
	MySQLDSN                    string
	ExportsDir                  string
	WorkerCount                 int
	QueueSize                   int
	TaskTimeout                 time.Duration
	PendingDispatchPollInterval time.Duration
	PendingDispatchTimeout      time.Duration
	ShutdownTimeout             time.Duration
}

func RunServe(parent context.Context, cfg Config) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger := newRuntimeLogger()
	metrics := observability.NewMetrics()

	lock, err := acquireServeLock(cfg.ServeLockFilePath)
	if err != nil {
		return err
	}
	defer lock.Release()

	taskService, executor, cleanup, err := newServeRuntime(cfg, logger, metrics)
	if err != nil {
		return err
	}
	defer cleanup()

	apiApp := app.New(taskService)
	httpServer := &http.Server{
		Addr:    cfg.ServerAddr,
		Handler: server.NewWithObservability(apiApp, logger, metrics),
	}
	defer shutdownHTTPServer(httpServer, logger, cfg.ShutdownTimeout)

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

	pendingCoordinator := NewPendingCoordinator(taskService, cfg, logger)
	taskService.SetPendingDispatchNotifier(pendingCoordinator.Enqueue)

	eventLoopDone := startExecutorEventLoop(executor, taskService, logger)
	defer eventLoopDone()

	go pendingCoordinator.Run(ctx)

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

func shutdownHTTPServer(httpServer *http.Server, logger *slog.Logger, timeout time.Duration) {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil && err != http.ErrServerClosed {
		logger.Error("http shutdown failed", "error", err)
	}
}

func newServeRuntime(cfg Config, logger *slog.Logger, metrics *observability.Metrics) (*service.Service, *service.Executor, func(), error) {
	taskStore, cleanup, err := newTaskStore(cfg)
	if err != nil {
		return nil, nil, nil, err
	}

	commandRunner := runner.NewTaskRunner(taskStore, cfg.ExportsDir)
	executor := service.NewExecutor(cfg.WorkerCount, cfg.QueueSize, commandRunner)
	executor.SetTaskTimeout(cfg.TaskTimeout)

	taskService := service.NewTaskService(taskStore, executor)
	taskService.SetLogger(logger)
	taskService.SetMetrics(metrics)

	return taskService, executor, cleanup, nil
}

func newTaskStore(cfg Config) (service.TaskStore, func(), error) {
	if cfg.StoreBackend == "mysql" {
		db, err := openMySQLDB(cfg)
		if err != nil {
			return nil, nil, fmt.Errorf("open mysql db: %w", err)
		}
		return store.NewMySQLStore(db), func() { _ = db.Close() }, nil
	}

	return store.NewFileStore(cfg.TasksFilePath), func() {}, nil
}

func openMySQLDB(cfg Config) (*sql.DB, error) {
	db, err := sql.Open(cfg.MySQLDriver, cfg.MySQLDSN)
	if err != nil {
		return nil, err
	}

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}

	return db, nil
}

func newRuntimeLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, nil))
}
