package service

import (
	"errors"
	"sync"

	"todo/runner"
	"todo/task"
)

type ExecuteStart struct {
	TaskID int
}

type ExecuteResult struct {
	TaskID   int
	Output   string
	ErrorMsg string
}

type Executor struct {
	workerCount int
	taskCh      chan task.Task
	startCh     chan ExecuteStart
	resultCh    chan ExecuteResult
	wg          sync.WaitGroup
}

func NewExecutor(workerCount, queueSize int) *Executor {
	return &Executor{
		workerCount: workerCount,
		taskCh:      make(chan task.Task, queueSize),
		startCh:     make(chan ExecuteStart, queueSize),
		resultCh:    make(chan ExecuteResult, queueSize),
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
	close(e.startCh)
	close(e.resultCh)
}

func (e *Executor) Submit(t task.Task) error {
	select {
	case e.taskCh <- t:
		return nil
	default:
		return errors.New("task queue is full")
	}
}

func (e *Executor) Starts() <-chan ExecuteStart {
	return e.startCh
}

func (e *Executor) Results() <-chan ExecuteResult {
	return e.resultCh
}

func (e *Executor) worker() {
	defer e.wg.Done()

	for t := range e.taskCh {
		e.startCh <- ExecuteStart{TaskID: t.ID}

		out, err := runner.Run(t.Command)
		if err != nil {
			e.resultCh <- ExecuteResult{
				TaskID:   t.ID,
				Output:   out,
				ErrorMsg: err.Error(),
			}
			continue
		}

		e.resultCh <- ExecuteResult{
			TaskID: t.ID,
			Output: out,
		}
	}
}
