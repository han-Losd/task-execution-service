```go
package service

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"sync"
	"time"

	"todo/model"
)

type ExecuteResult struct {
	TaskID     int
	Output     string
	Err        error
	FinishedAt time.Time
}

type Executor struct {
	workerCount int
	taskCh      chan model.Task
	resultCh    chan ExecuteResult
	wg          sync.WaitGroup
}

func NewExecutor(workerCount, queueSize int) *Executor {
	return &Executor{
		workerCount: workerCount,
		taskCh:      make(chan model.Task, queueSize),
		resultCh:    make(chan ExecuteResult, queueSize),
	}
}

func (e *Executor) Start(ctx context.Context) {
	for i := 0; i < e.workerCount; i++ {
		e.wg.Add(1)
		go e.worker(ctx)
	}
}

func (e *Executor) Stop() {
	close(e.taskCh)
	e.wg.Wait()
	close(e.resultCh)
}

func (e *Executor) Submit(task model.Task) error {
	select {
	case e.taskCh <- task:
		return nil
	default:
		return errors.New("task queue is full")
	}
}

func (e *Executor) Results() <-chan ExecuteResult {
	return e.resultCh
}

func (e *Executor) worker(ctx context.Context) {
	defer e.wg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		case task, ok := <-e.taskCh:
			if !ok {
				return
			}

			output, err := runCommand(ctx, task.Command)

			e.resultCh <- ExecuteResult{
				TaskID:     task.ID,
				Output:     output,
				Err:        err,
				FinishedAt: time.Now(),
			}
		}
	}
}

func runCommand(ctx context.Context, command string) (string, error) {
	if command == "" {
		return "", errors.New("empty command")
	}

	cmd := exec.CommandContext(ctx, "sh", "-c", command)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if stderr.Len() > 0 {
			return stderr.String(), err
		}
		return stdout.String(), err
	}

	return stdout.String(), nil
}

```

