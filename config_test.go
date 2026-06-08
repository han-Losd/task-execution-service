package main

import (
	"os"
	"testing"
	"time"

	"todo/task"
)

func TestLoadConfigUsesDefaults(t *testing.T) {
	// 验证未提供环境变量时会回退到内置默认配置。
	restoreDefaultMaxAttempts := task.DefaultMaxAttempts
	t.Cleanup(func() {
		task.DefaultMaxAttempts = restoreDefaultMaxAttempts
	})

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}

	if cfg.ServerAddr != defaultServerAddr {
		t.Fatalf("ServerAddr = %q, want %q", cfg.ServerAddr, defaultServerAddr)
	}
	if cfg.StoreBackend != defaultStoreBackend {
		t.Fatalf("StoreBackend = %q, want %q", cfg.StoreBackend, defaultStoreBackend)
	}
	if cfg.DefaultMaxAttempts != restoreDefaultMaxAttempts {
		t.Fatalf("DefaultMaxAttempts = %d, want %d", cfg.DefaultMaxAttempts, restoreDefaultMaxAttempts)
	}
	if cfg.TaskTimeout != defaultTaskTimeout {
		t.Fatalf("TaskTimeout = %s, want %s", cfg.TaskTimeout, defaultTaskTimeout)
	}
	if cfg.ClientTimeout != defaultClientTimeout {
		t.Fatalf("ClientTimeout = %s, want %s", cfg.ClientTimeout, defaultClientTimeout)
	}
}

func TestLoadConfigOverridesEnvironment(t *testing.T) {
	// 验证环境变量提供的配置会覆盖默认值，但在 apply 前不会污染全局状态。
	restoreDefaultMaxAttempts := task.DefaultMaxAttempts
	t.Cleanup(func() {
		task.DefaultMaxAttempts = restoreDefaultMaxAttempts
	})

	t.Setenv("TODO_SERVER_ADDR", "127.0.0.1:9090")
	t.Setenv("TODO_STORE_BACKEND", "mysql")
	t.Setenv("TODO_TASKS_FILE", "tmp/tasks.json")
	t.Setenv("TODO_SERVE_LOCK_FILE", "tmp/serve.lock")
	t.Setenv("TODO_MYSQL_DRIVER", "mysql")
	t.Setenv("TODO_MYSQL_DSN", "user:pass@tcp(localhost:3306)/todo")
	t.Setenv("TODO_DEFAULT_MAX_ATTEMPTS", "7")
	t.Setenv("TODO_WORKER_COUNT", "3")
	t.Setenv("TODO_QUEUE_SIZE", "12")
	t.Setenv("TODO_TASK_TIMEOUT", "45s")
	t.Setenv("TODO_PENDING_DISPATCH_POLL_INTERVAL", "750ms")
	t.Setenv("TODO_PENDING_DISPATCH_TIMEOUT", "9s")
	t.Setenv("TODO_SHUTDOWN_TIMEOUT", "8s")
	t.Setenv("TODO_CLIENT_TIMEOUT", "4s")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}

	if cfg.ServerAddr != "127.0.0.1:9090" {
		t.Fatalf("ServerAddr = %q, want override", cfg.ServerAddr)
	}
	if cfg.StoreBackend != "mysql" {
		t.Fatalf("StoreBackend = %q, want mysql", cfg.StoreBackend)
	}
	if cfg.TasksFilePath != "tmp/tasks.json" {
		t.Fatalf("TasksFilePath = %q, want override", cfg.TasksFilePath)
	}
	if cfg.MySQLDriver != "mysql" {
		t.Fatalf("MySQLDriver = %q, want mysql", cfg.MySQLDriver)
	}
	if cfg.MySQLDSN != "user:pass@tcp(localhost:3306)/todo" {
		t.Fatalf("MySQLDSN = %q, want override", cfg.MySQLDSN)
	}
	if cfg.ServeLockFilePath != "tmp/serve.lock" {
		t.Fatalf("ServeLockFilePath = %q, want override", cfg.ServeLockFilePath)
	}
	if cfg.DefaultMaxAttempts != 7 {
		t.Fatalf("DefaultMaxAttempts = %d, want 7", cfg.DefaultMaxAttempts)
	}
	if cfg.WorkerCount != 3 {
		t.Fatalf("WorkerCount = %d, want 3", cfg.WorkerCount)
	}
	if cfg.QueueSize != 12 {
		t.Fatalf("QueueSize = %d, want 12", cfg.QueueSize)
	}
	if cfg.TaskTimeout != 45*time.Second {
		t.Fatalf("TaskTimeout = %s, want 45s", cfg.TaskTimeout)
	}
	if cfg.PendingDispatchPollInterval != 750*time.Millisecond {
		t.Fatalf("PendingDispatchPollInterval = %s, want 750ms", cfg.PendingDispatchPollInterval)
	}
	if cfg.PendingDispatchTimeout != 9*time.Second {
		t.Fatalf("PendingDispatchTimeout = %s, want 9s", cfg.PendingDispatchTimeout)
	}
	if cfg.ShutdownTimeout != 8*time.Second {
		t.Fatalf("ShutdownTimeout = %s, want 8s", cfg.ShutdownTimeout)
	}
	if cfg.ClientTimeout != 4*time.Second {
		t.Fatalf("ClientTimeout = %s, want 4s", cfg.ClientTimeout)
	}
	if task.DefaultMaxAttempts != restoreDefaultMaxAttempts {
		t.Fatalf("task.DefaultMaxAttempts = %d, want unchanged %d before applyConfig", task.DefaultMaxAttempts, restoreDefaultMaxAttempts)
	}
}

func TestApplyConfigSetsTaskDefaults(t *testing.T) {
	// 验证 applyConfig 会把配置中的默认重试次数写回任务全局默认值。
	restoreDefaultMaxAttempts := task.DefaultMaxAttempts
	t.Cleanup(func() {
		task.DefaultMaxAttempts = restoreDefaultMaxAttempts
	})

	applyConfig(Config{DefaultMaxAttempts: 7})

	if task.DefaultMaxAttempts != 7 {
		t.Fatalf("task.DefaultMaxAttempts = %d, want 7", task.DefaultMaxAttempts)
	}
}

func TestLoadConfigRejectsInvalidInteger(t *testing.T) {
	// 验证整数型配置出现非法字符串时会立即报解析错误。
	t.Setenv("TODO_WORKER_COUNT", "nope")

	_, err := loadConfig()
	if err == nil {
		t.Fatal("loadConfig() succeeded, want parse error")
	}
}

func TestMain(m *testing.M) {
	// 在整个测试包启动前清空相关环境变量，避免本机环境污染配置测试。
	for _, envKey := range []string{
		"TODO_SERVER_ADDR",
		"TODO_STORE_BACKEND",
		"TODO_TASKS_FILE",
		"TODO_SERVE_LOCK_FILE",
		"TODO_MYSQL_DRIVER",
		"TODO_MYSQL_DSN",
		"TODO_DEFAULT_MAX_ATTEMPTS",
		"TODO_WORKER_COUNT",
		"TODO_QUEUE_SIZE",
		"TODO_TASK_TIMEOUT",
		"TODO_PENDING_DISPATCH_POLL_INTERVAL",
		"TODO_PENDING_DISPATCH_TIMEOUT",
		"TODO_SHUTDOWN_TIMEOUT",
		"TODO_CLIENT_TIMEOUT",
	} {
		_ = os.Unsetenv(envKey)
	}

	os.Exit(m.Run())
}
