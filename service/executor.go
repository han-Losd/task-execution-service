package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"todo/runner"
	"todo/task"
)

const (
	EventStart  = "start"
	EventResult = "result"
)

const (
	ExecutorCreated  = "created"
	ExecutorRunning  = "running"
	ExecutorStopping = "stopping"
	ExecutorStopped  = "stopped"
)

const defaultTaskTimeout = 30 * time.Second

var (
	ErrExecutorNotStarted = errors.New("executor not started")
	ErrExecutorStopping   = errors.New("executor stopping")
	ErrExecutorStopped    = errors.New("executor stopped")
	ErrTaskQueueFull      = errors.New("task queue is full")
)

type Event struct {
	Type       string
	TaskID     int
	Output     string
	ErrorMsg   string
	ResultPath string
}

type Executor struct {
	workerCount int
	taskCh      chan task.Task
	eventCh     chan Event
	runner      runner.Runner
	wg          sync.WaitGroup
	mu          sync.Mutex
	state       string
	taskTimeout time.Duration
}

func NewExecutor(workerCount, queueSize int, cmdRunner runner.Runner) *Executor {
	if cmdRunner == nil {
		cmdRunner = runner.NewShellRunner()
	}

	if workerCount <= 0 {
		workerCount = 1
	}

	if queueSize <= 0 {
		queueSize = 1
	}

	return &Executor{
		workerCount: workerCount,
		taskCh:      make(chan task.Task, queueSize),
		eventCh:     make(chan Event, queueSize),
		runner:      cmdRunner,
		state:       ExecutorCreated,
		taskTimeout: defaultTaskTimeout,
	}
}

func (e *Executor) Start(ctx context.Context) {
	e.mu.Lock()
	switch e.state {
	case ExecutorRunning, ExecutorStopping, ExecutorStopped:
		e.mu.Unlock()
		return
	}

	e.state = ExecutorRunning
	e.mu.Unlock()

	if ctx != nil {
		go func() {
			<-ctx.Done()
			e.Stop()
		}()
	}

	for i := 0; i < e.workerCount; i++ {
		e.wg.Add(1)
		go e.worker()
	}
}

func (e *Executor) Stop() {
	e.mu.Lock()
	switch e.state {
	case ExecutorStopped, ExecutorStopping:
		e.mu.Unlock()
		return
	case ExecutorCreated:
		e.state = ExecutorStopped
		e.mu.Unlock()
		return
	}

	e.state = ExecutorStopping
	close(e.taskCh)
	e.mu.Unlock()

	e.wg.Wait()

	e.mu.Lock()
	e.state = ExecutorStopped
	close(e.eventCh)
	e.mu.Unlock()
}

func (e *Executor) Submit(t task.Task) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	switch e.state {
	case ExecutorCreated:
		return ErrExecutorNotStarted
	case ExecutorStopping:
		return ErrExecutorStopping
	case ExecutorStopped:
		return ErrExecutorStopped
	}

	select {
	case e.taskCh <- t:
		return nil
	default:
		return ErrTaskQueueFull
	}
}

func (e *Executor) DispatchAvailability() error {
	if e == nil {
		return ErrExecutorNotStarted
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	switch e.state {
	case ExecutorCreated:
		return ErrExecutorNotStarted
	case ExecutorStopping:
		return ErrExecutorStopping
	case ExecutorStopped:
		return ErrExecutorStopped
	default:
		return nil
	}
}

func (e *Executor) Events() <-chan Event {
	return e.eventCh
}

func (e *Executor) SetTaskTimeout(timeout time.Duration) {
	if timeout <= 0 {
		return
	}

	e.mu.Lock()
	e.taskTimeout = timeout
	e.mu.Unlock()
}

func (e *Executor) worker() {
	defer e.wg.Done()

	for taskToRun := range e.taskCh {
		e.eventCh <- Event{
			Type:   EventStart,
			TaskID: taskToRun.ID,
		}

		taskCtx, cancel := context.WithTimeout(context.Background(), e.taskTimeout)
		resultData, err := e.runner.RunTask(taskCtx, taskToRun.ID, taskToRun.Type, taskToRun.Command)
		cancel()

		result := Event{
			Type:       EventResult,
			TaskID:     taskToRun.ID,
			Output:     resultData.Output,
			ResultPath: resultData.ResultPath,
		}
		if err != nil {
			result.ErrorMsg = err.Error()
		}

		e.eventCh <- result
	}
}
