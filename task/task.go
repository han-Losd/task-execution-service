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

var DefaultMaxAttempts = 3

type Task struct {
	ID          int       `json:"id"`
	Title       string    `json:"title"`
	Status      string    `json:"status"`
	Command     string    `json:"command"`
	Output      string    `json:"output"`
	ErrorMsg    string    `json:"error_msg"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"max_attempts"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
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
	if t.Attempts < 0 {
		t.Attempts = 0
	}

	if t.MaxAttempts <= 0 {
		t.MaxAttempts = DefaultMaxAttempts
	}
}
