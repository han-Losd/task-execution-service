package service

import (
	"context"
	"errors"
	"fmt"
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

type Event struct {
	Type     string
	TaskID   int
	Output   string
	ErrorMsg string
}

type Executor struct {
	workerCount int
	taskCh      chan task.Task
	eventCh     chan Event
	runner      runner.Runner
	wg          sync.WaitGroup
	mu          sync.Mutex
	state       string
	ctx         context.Context
	cancel      context.CancelFunc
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

	if ctx == nil {
		ctx = context.Background()
	}

	e.ctx, e.cancel = context.WithCancel(ctx)
	e.state = ExecutorRunning
	e.mu.Unlock()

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
	if e.cancel != nil {
		e.cancel()
	}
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
		return fmt.Errorf("executor not started")
	case ExecutorStopping, ExecutorStopped:
		return fmt.Errorf("executor stopped")
	}

	select {
	case e.taskCh <- t:
		return nil
	default:
		return errors.New("task queue is full")
	}
}

func (e *Executor) Events() <-chan Event {
	return e.eventCh
}

func (e *Executor) worker() {
	defer e.wg.Done()

	for {
		select {
		case <-e.ctx.Done():
			return
		case taskToRun, ok := <-e.taskCh:
			if !ok {
				return
			}

			e.eventCh <- Event{
				Type:   EventStart,
				TaskID: taskToRun.ID,
			}

			taskCtx, cancel := context.WithTimeout(e.ctx, e.taskTimeout)
			output, err := e.runner.RunCommand(taskCtx, taskToRun.Command)
			cancel()

			result := Event{
				Type:   EventResult,
				TaskID: taskToRun.ID,
				Output: output,
			}
			if err != nil {
				result.ErrorMsg = err.Error()
			}

			e.eventCh <- result
		}
	}
}
