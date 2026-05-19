package task

const (
	DefaultMaxAttempts = 3

	StatusReady     = "ready"
	StatusPending   = "pending"
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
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
