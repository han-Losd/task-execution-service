```go
package model
import "time"
const (
	StatusPending = "pending"
	StatusSuccess = "success"
	StatusRunning = "running"
	StatusFailed  = "failed"
)

type Task struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Command string `json:"command"`
	Output  string `json:"output"`
    ErrorMsg   string    `json:"error_msg"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
    
}

```

