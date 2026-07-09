package service

import (
	"context"
	"testing"
	"time"

	"todo/runner"
	"todo/task"
)

type blockingRunner struct {
	started chan struct{}
	release chan struct{}
}

func newBlockingRunner() *blockingRunner {
	return &blockingRunner{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (r *blockingRunner) RunTask(ctx context.Context, taskID int, taskType, command string) (runner.Result, error) {
	select {
	case <-r.started:
	default:
		close(r.started)
	}

	select {
	case <-r.release:
		return runner.Result{Output: "done"}, nil
	case <-ctx.Done():
		return runner.Result{}, ctx.Err()
	}
}

func TestExecutorStopDrainsRunningTaskAndClosesEvents(t *testing.T) {
	// 验证 Stop 会等待当前任务跑完，并在收尾后关闭事件通道。
	runner := newBlockingRunner()
	executor := NewExecutor(1, 2, runner)
	executor.Start(context.Background())

	if err := executor.Submit(task.Task{ID: 1, Command: "echo ok"}); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}

	select {
	case <-runner.started:
	case <-time.After(time.Second):
		t.Fatal("task did not start")
	}

	stopDone := make(chan struct{})
	go func() {
		executor.Stop()
		close(stopDone)
	}()

	select {
	case <-stopDone:
		t.Fatal("Stop() returned before running task completed")
	case <-time.After(50 * time.Millisecond):
	}

	close(runner.release)

	var events []Event
collect:
	for {
		select {
		case event, ok := <-executor.Events():
			if !ok {
				break collect
			}
			events = append(events, event)
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for executor events to close")
		}
	}

	select {
	case <-stopDone:
	case <-time.After(time.Second):
		t.Fatal("Stop() did not return after task completed")
	}

	if len(events) != 2 {
		t.Fatalf("events count = %d, want 2", len(events))
	}
	if events[0].Type != EventStart {
		t.Fatalf("first event = %s, want %s", events[0].Type, EventStart)
	}
	if events[1].Type != EventResult {
		t.Fatalf("second event = %s, want %s", events[1].Type, EventResult)
	}
	if events[1].ErrorMsg != "" {
		t.Fatalf("result error = %q, want empty", events[1].ErrorMsg)
	}
}

func TestExecutorRejectsSubmitAfterStop(t *testing.T) {
	// 验证 executor 停止后不会再接受新任务。
	executor := NewExecutor(1, 1, nil)
	executor.Start(context.Background())
	executor.Stop()

	if err := executor.Submit(task.Task{ID: 1, Command: "echo ok"}); err == nil {
		t.Fatal("Submit() succeeded after executor stopped")
	}
}

func TestExecutorStopDoesNotCancelRunningTask(t *testing.T) {
	// 验证 Stop 不会粗暴打断已经开始执行的任务。
	runner := newBlockingRunner()
	executor := NewExecutor(1, 1, runner)
	executor.Start(context.Background())

	if err := executor.Submit(task.Task{ID: 1, Command: "echo ok"}); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}

	select {
	case <-runner.started:
	case <-time.After(time.Second):
		t.Fatal("task did not start")
	}

	resultDone := make(chan Event, 1)
	go func() {
		for event := range executor.Events() {
			if event.Type == EventResult {
				resultDone <- event
				return
			}
		}
	}()

	go executor.Stop()
	time.Sleep(50 * time.Millisecond)
	close(runner.release)

	select {
	case event := <-resultDone:
		if event.ErrorMsg != "" {
			t.Fatalf("result error = %q, want empty", event.ErrorMsg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for result event")
	}
}
