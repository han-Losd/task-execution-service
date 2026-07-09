package task

import "time"

const (
	StatusReady = "ready"
	// StatusPending 表示执行请求已经被接受并持久化，
	// 但任务还没有进入 executor。
	StatusPending   = "pending"
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
)

const (
	TaskTypeCommand     = "command"
	TaskTypeExportTasks = "export_tasks"
)

var DefaultMaxAttempts = 3

type Task struct {
	ID          int        `json:"id"`
	Title       string     `json:"title"`
	Type        string     `json:"type"`
	Status      string     `json:"status"`
	Command     string     `json:"command"`
	Output      string     `json:"output"`
	ErrorMsg    string     `json:"error_msg"`
	ResultPath  string     `json:"result_path"`
	Attempts    int        `json:"attempts"`
	MaxAttempts int        `json:"max_attempts"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

func IsValidStatus(status string) bool {
	switch status {
	case StatusReady, StatusPending, StatusQueued, StatusRunning, StatusSucceeded, StatusFailed:
		return true
	default:
		return false
	}
}

func IsActiveStatus(status string) bool {
	return status == StatusPending || status == StatusQueued || status == StatusRunning
}

func IsFinishedStatus(status string) bool {
	return status == StatusSucceeded || status == StatusFailed
}

func ApplyRetryDefaults(t *Task) {
	if t.Type == "" {
		t.Type = TaskTypeCommand
	}

	if t.Attempts < 0 {
		t.Attempts = 0
	}

	if t.MaxAttempts <= 0 {
		t.MaxAttempts = DefaultMaxAttempts
	}
}

func IsValidType(taskType string) bool {
	switch taskType {
	case TaskTypeCommand, TaskTypeExportTasks:
		return true
	default:
		return false
	}
}

func RequiresCommand(t Task) bool {
	return t.Type == "" || t.Type == TaskTypeCommand
}
