package main

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"todo/task"
)

const (
	defaultServerAddr                  = "127.0.0.1:8080"
	defaultTasksFilePath               = "data/tasks.json"
	defaultServeLockFilePath           = "data/serve.lock"
	defaultWorkerCount                 = 2
	defaultQueueSize                   = 8
	defaultTaskTimeout                 = 30 * time.Second
	defaultPendingDispatchPollInterval = 300 * time.Millisecond
	defaultPendingDispatchTimeout      = 6 * time.Second
	defaultShutdownTimeout             = 5 * time.Second
	defaultClientTimeout               = 5 * time.Second
	defaultStoreBackend                = "file"
	defaultMySQLDriver                 = "mysql"
	defaultExportsDir                  = "data/exports"
)

type Config struct {
	StoreBackend                string
	ServerAddr                  string
	TasksFilePath               string
	ServeLockFilePath           string
	MySQLDriver                 string
	MySQLDSN                    string
	ExportsDir                  string
	DefaultMaxAttempts          int
	WorkerCount                 int
	QueueSize                   int
	TaskTimeout                 time.Duration
	PendingDispatchPollInterval time.Duration
	PendingDispatchTimeout      time.Duration
	ShutdownTimeout             time.Duration
	ClientTimeout               time.Duration
}

func loadConfig() (Config, error) {
	cfg := Config{
		StoreBackend:                defaultStoreBackend,
		ServerAddr:                  defaultServerAddr,
		TasksFilePath:               defaultTasksFilePath,
		ServeLockFilePath:           defaultServeLockFilePath,
		MySQLDriver:                 defaultMySQLDriver,
		ExportsDir:                  defaultExportsDir,
		DefaultMaxAttempts:          task.DefaultMaxAttempts,
		WorkerCount:                 defaultWorkerCount,
		QueueSize:                   defaultQueueSize,
		TaskTimeout:                 defaultTaskTimeout,
		PendingDispatchPollInterval: defaultPendingDispatchPollInterval,
		PendingDispatchTimeout:      defaultPendingDispatchTimeout,
		ShutdownTimeout:             defaultShutdownTimeout,
		ClientTimeout:               defaultClientTimeout,
	}

	overrideString(&cfg.StoreBackend, "TODO_STORE_BACKEND")
	overrideString(&cfg.ServerAddr, "TODO_SERVER_ADDR")
	overrideString(&cfg.TasksFilePath, "TODO_TASKS_FILE")
	overrideString(&cfg.ServeLockFilePath, "TODO_SERVE_LOCK_FILE")
	overrideString(&cfg.MySQLDriver, "TODO_MYSQL_DRIVER")
	overrideString(&cfg.MySQLDSN, "TODO_MYSQL_DSN")
	overrideString(&cfg.ExportsDir, "TODO_EXPORTS_DIR")

	if err := overrideInt(&cfg.DefaultMaxAttempts, "TODO_DEFAULT_MAX_ATTEMPTS"); err != nil {
		return Config{}, err
	}
	if err := overrideInt(&cfg.WorkerCount, "TODO_WORKER_COUNT"); err != nil {
		return Config{}, err
	}
	if err := overrideInt(&cfg.QueueSize, "TODO_QUEUE_SIZE"); err != nil {
		return Config{}, err
	}
	if err := overrideDuration(&cfg.TaskTimeout, "TODO_TASK_TIMEOUT"); err != nil {
		return Config{}, err
	}
	if err := overrideDuration(&cfg.PendingDispatchPollInterval, "TODO_PENDING_DISPATCH_POLL_INTERVAL"); err != nil {
		return Config{}, err
	}
	if err := overrideDuration(&cfg.PendingDispatchTimeout, "TODO_PENDING_DISPATCH_TIMEOUT"); err != nil {
		return Config{}, err
	}
	if err := overrideDuration(&cfg.ShutdownTimeout, "TODO_SHUTDOWN_TIMEOUT"); err != nil {
		return Config{}, err
	}
	if err := overrideDuration(&cfg.ClientTimeout, "TODO_CLIENT_TIMEOUT"); err != nil {
		return Config{}, err
	}

	if cfg.DefaultMaxAttempts <= 0 {
		return Config{}, fmt.Errorf("TODO_DEFAULT_MAX_ATTEMPTS must be greater than 0")
	}
	if cfg.WorkerCount <= 0 {
		return Config{}, fmt.Errorf("TODO_WORKER_COUNT must be greater than 0")
	}
	if cfg.QueueSize <= 0 {
		return Config{}, fmt.Errorf("TODO_QUEUE_SIZE must be greater than 0")
	}
	if cfg.TaskTimeout <= 0 {
		return Config{}, fmt.Errorf("TODO_TASK_TIMEOUT must be greater than 0")
	}
	if cfg.PendingDispatchPollInterval <= 0 {
		return Config{}, fmt.Errorf("TODO_PENDING_DISPATCH_POLL_INTERVAL must be greater than 0")
	}
	if cfg.PendingDispatchTimeout <= 0 {
		return Config{}, fmt.Errorf("TODO_PENDING_DISPATCH_TIMEOUT must be greater than 0")
	}
	if cfg.ShutdownTimeout <= 0 {
		return Config{}, fmt.Errorf("TODO_SHUTDOWN_TIMEOUT must be greater than 0")
	}
	if cfg.ClientTimeout <= 0 {
		return Config{}, fmt.Errorf("TODO_CLIENT_TIMEOUT must be greater than 0")
	}
	if cfg.StoreBackend != "file" && cfg.StoreBackend != "mysql" {
		return Config{}, fmt.Errorf("TODO_STORE_BACKEND must be one of file or mysql")
	}
	if cfg.StoreBackend == "mysql" {
		if cfg.MySQLDriver == "" {
			return Config{}, fmt.Errorf("TODO_MYSQL_DRIVER is required when TODO_STORE_BACKEND=mysql")
		}
		if cfg.MySQLDSN == "" {
			return Config{}, fmt.Errorf("TODO_MYSQL_DSN is required when TODO_STORE_BACKEND=mysql")
		}
	}
	if cfg.ExportsDir == "" {
		return Config{}, fmt.Errorf("TODO_EXPORTS_DIR must not be empty")
	}

	return cfg, nil
}

func applyConfig(cfg Config) {
	task.DefaultMaxAttempts = cfg.DefaultMaxAttempts
}

func controlBaseURL(cfg Config) string {
	return "http://" + cfg.ServerAddr
}

func newHTTPClient(cfg Config) *http.Client {
	return &http.Client{Timeout: cfg.ClientTimeout}
}

func overrideString(target *string, envKey string) {
	if value := os.Getenv(envKey); value != "" {
		*target = value
	}
}

func overrideInt(target *int, envKey string) error {
	value := os.Getenv(envKey)
	if value == "" {
		return nil
	}

	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("%s: parse int: %w", envKey, err)
	}

	*target = parsed
	return nil
}

func overrideDuration(target *time.Duration, envKey string) error {
	value := os.Getenv(envKey)
	if value == "" {
		return nil
	}

	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fmt.Errorf("%s: parse duration: %w", envKey, err)
	}

	*target = parsed
	return nil
}
