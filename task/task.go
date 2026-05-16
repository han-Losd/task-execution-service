package task

const (
	StatusPending = "pending"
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
