package task

const (
	DefaultMaxAttempts = 3

	StatusReady   = "ready"
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusRetry   = "retry"
	StatusSuccess = "success"
	StatusFailed  = "failed"
)

type Task struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	Command     string `json:"command"`
	Output      string `json:"output"`
	ErrorMsg    string `json:"error_msg"`
	Attempts    int    `json:"attempts"`
	MaxAttempts int    `json:"max_attempts"`
}

func IsValidStatus(status string) bool {
	switch status {
	case StatusReady, StatusQueued, StatusRunning, StatusRetry, StatusSuccess, StatusFailed:
		return true
	default:
		return false
	}
}

func IsActiveStatus(status string) bool {
	return status == StatusQueued || status == StatusRunning
}

func IsFinishedStatus(status string) bool {
	return status == StatusSuccess || status == StatusFailed
}

func ApplyRetryDefaults(t *Task) {
	if t.Attempts < 0 {
		t.Attempts = 0
	}

	if t.MaxAttempts <= 0 {
		t.MaxAttempts = DefaultMaxAttempts
	}
}
