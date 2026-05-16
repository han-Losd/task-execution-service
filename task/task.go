package task

const (
	StatusReady   = "ready"
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusSuccess = "success"
	StatusFailed  = "failed"
)

type Task struct {
	ID       int    `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Command  string `json:"command"`
	Output   string `json:"output"`
	ErrorMsg string `json:"error_msg"`
}

func IsValidStatus(status string) bool {
	switch status {
	case StatusReady, StatusQueued, StatusRunning, StatusSuccess, StatusFailed:
		return true
	default:
		return false
	}
}
