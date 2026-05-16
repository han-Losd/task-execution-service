package service

import (
	"errors"
	"sync"

	"todo/runner"
	"todo/task"
)

const (
	EventStart  = "start"
	EventResult = "result"
)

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
}

func NewExecutor(workerCount, queueSize int, cmdRunner runner.Runner) *Executor {
	if cmdRunner == nil {
		cmdRunner = runner.NewShellRunner()
	}

	return &Executor{
		workerCount: workerCount,
		taskCh:      make(chan task.Task, queueSize),
		eventCh:     make(chan Event, queueSize),
		runner:      cmdRunner,
	}
}

func (e *Executor) Start() {
	for i := 0; i < e.workerCount; i++ {
		e.wg.Add(1)
		go e.worker()
	}
}

func (e *Executor) Stop() {
	close(e.taskCh)
	e.wg.Wait()
	close(e.eventCh)
}

func (e *Executor) Submit(t task.Task) error {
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

	for t := range e.taskCh {
		e.eventCh <- Event{
			Type:   EventStart,
			TaskID: t.ID,
		}

		out, err := e.runner.RunCommand(t.Command)
		if err != nil {
			e.eventCh <- Event{
				Type:     EventResult,
				TaskID:   t.ID,
				Output:   out,
				ErrorMsg: err.Error(),
			}
			continue
		}

		e.eventCh <- Event{
			Type:   EventResult,
			TaskID: t.ID,
			Output: out,
		}
	}
}
