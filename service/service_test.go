package service

import (
	"strings"
	"testing"
	"time"

	"todo/store"
	"todo/task"
)

func seedTasks(t *testing.T, st *store.Store, seeded []task.Task) {
	t.Helper()

	if err := st.Update(func([]task.Task) ([]task.Task, error) {
		return seeded, nil
	}); err != nil {
		t.Fatalf("seed tasks: %v", err)
	}
}

func TestDeleteTaskRejectsActiveTask(t *testing.T) {
	for _, status := range []string{task.StatusQueued, task.StatusRunning} {
		t.Run(status, func(t *testing.T) {
			st := store.NewFileStore(t.TempDir() + "/tasks.json")
			executor := NewExecutor(1, 1, nil)
			svc := NewTaskService(st, executor)

			seedTasks(t, st, []task.Task{{
				ID:          1,
				Title:       "demo",
				Status:      status,
				Command:     "echo ok",
				MaxAttempts: task.DefaultMaxAttempts,
			}})

			err := svc.DeleteTask(1)
			if err == nil || !strings.Contains(err.Error(), "cannot delete active task") {
				t.Fatalf("DeleteTask() error = %v, want active-task rejection", err)
			}

			tasks, err := st.Load()
			if err != nil {
				t.Fatalf("load tasks: %v", err)
			}

			if len(tasks) != 1 || tasks[0].Status != status {
				t.Fatalf("tasks after delete = %#v, want original active task intact", tasks)
			}
		})
	}
}

func TestRecoverTasksMovesRunningToQueued(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := NewTaskService(st, NewExecutor(1, 1, nil))

	seedTasks(t, st, []task.Task{
		{
			ID:          1,
			Title:       "running task",
			Status:      task.StatusRunning,
			Command:     "echo ok",
			Attempts:    1,
			MaxAttempts: 3,
		},
		{
			ID:          2,
			Title:       "queued task",
			Status:      task.StatusQueued,
			Command:     "echo later",
			Attempts:    2,
			MaxAttempts: 3,
		},
	})

	if err := svc.RecoverTasks(); err != nil {
		t.Fatalf("RecoverTasks() error = %v", err)
	}

	tasks, err := st.Load()
	if err != nil {
		t.Fatalf("load tasks: %v", err)
	}

	if tasks[0].Status != task.StatusQueued {
		t.Fatalf("running task status = %s, want %s", tasks[0].Status, task.StatusQueued)
	}
	if tasks[0].Attempts != 1 {
		t.Fatalf("running task attempts = %d, want 1", tasks[0].Attempts)
	}
	if !strings.Contains(tasks[0].ErrorMsg, recoveredRunningMsg) {
		t.Fatalf("running task error = %q, want recovery marker", tasks[0].ErrorMsg)
	}

	if tasks[1].Status != task.StatusQueued {
		t.Fatalf("queued task status = %s, want %s", tasks[1].Status, task.StatusQueued)
	}
	if tasks[1].Attempts != 2 {
		t.Fatalf("queued task attempts = %d, want 2", tasks[1].Attempts)
	}
}

func TestRecoverTasksIsIdempotentWhenNoRunningTasksRemain(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := NewTaskService(st, NewExecutor(1, 1, nil))

	seedTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "queued task",
		Status:      task.StatusQueued,
		Command:     "echo ok",
		ErrorMsg:    recoveredRunningMsg,
		Attempts:    1,
		MaxAttempts: 3,
	}})

	if err := svc.RecoverTasks(); err != nil {
		t.Fatalf("RecoverTasks() error = %v", err)
	}

	tasks, err := st.Load()
	if err != nil {
		t.Fatalf("load tasks: %v", err)
	}

	if tasks[0].ErrorMsg != recoveredRunningMsg {
		t.Fatalf("error_msg = %q, want %q", tasks[0].ErrorMsg, recoveredRunningMsg)
	}
}

func TestHandleResultRequeuesTaskOnRetryableError(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := &Executor{
		taskCh: make(chan task.Task, 1),
		state:  ExecutorRunning,
	}
	svc := NewTaskService(st, executor)

	original := task.Task{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusRunning,
		Command:     "false",
		Output:      "partial output",
		ErrorMsg:    "command failed",
		Attempts:    1,
		MaxAttempts: 3,
	}
	seedTasks(t, st, []task.Task{original})

	err := svc.HandleResult(Event{
		Type:     EventResult,
		TaskID:   1,
		Output:   "partial output",
		ErrorMsg: "command failed",
	})
	if err != nil {
		t.Fatalf("HandleResult() error = %v", err)
	}

	tasks, err := st.Load()
	if err != nil {
		t.Fatalf("load tasks: %v", err)
	}

	if len(tasks) != 1 {
		t.Fatalf("tasks count = %d, want 1", len(tasks))
	}

	got := tasks[0]
	if got.Status != task.StatusQueued {
		t.Fatalf("status = %s, want %s", got.Status, task.StatusQueued)
	}
	if got.Attempts != original.Attempts {
		t.Fatalf("attempts = %d, want %d", got.Attempts, original.Attempts)
	}
	if got.Output != original.Output {
		t.Fatalf("output = %q, want %q", got.Output, original.Output)
	}
	if got.ErrorMsg != original.ErrorMsg {
		t.Fatalf("error_msg = %q, want %q", got.ErrorMsg, original.ErrorMsg)
	}

	select {
	case queued := <-executor.taskCh:
		if queued.ID != original.ID {
			t.Fatalf("queued task id = %d, want %d", queued.ID, original.ID)
		}
		if queued.Status != task.StatusQueued {
			t.Fatalf("queued task status = %s, want %s", queued.Status, task.StatusQueued)
		}
	case <-time.After(time.Second):
		t.Fatal("expected task to be requeued")
	}
}

func TestHandleResultKeepsTaskQueuedWhenRetryDispatchFails(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := NewExecutor(1, 1, nil)
	svc := NewTaskService(st, executor)

	original := task.Task{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusRunning,
		Command:     "false",
		Output:      "partial output",
		ErrorMsg:    "command failed",
		Attempts:    1,
		MaxAttempts: 3,
	}
	seedTasks(t, st, []task.Task{original})

	err := svc.HandleResult(Event{
		Type:     EventResult,
		TaskID:   1,
		Output:   "partial output",
		ErrorMsg: "command failed",
	})
	if err != nil {
		t.Fatalf("HandleResult() error = %v", err)
	}

	tasks, err := st.Load()
	if err != nil {
		t.Fatalf("load tasks: %v", err)
	}

	if len(tasks) != 1 {
		t.Fatalf("tasks count = %d, want 1", len(tasks))
	}

	got := tasks[0]
	if got.Status != task.StatusQueued {
		t.Fatalf("status = %s, want %s", got.Status, task.StatusQueued)
	}
	if got.Attempts != original.Attempts {
		t.Fatalf("attempts = %d, want %d", got.Attempts, original.Attempts)
	}
	if got.Output != original.Output {
		t.Fatalf("output = %q, want %q", got.Output, original.Output)
	}
	if !strings.Contains(got.ErrorMsg, original.ErrorMsg) || !strings.Contains(got.ErrorMsg, "requeue dispatch failed") {
		t.Fatalf("error_msg = %q, want original failure plus requeue dispatch failure", got.ErrorMsg)
	}
}

func TestHandleResultMarksFailedWhenAttemptsExhausted(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := NewExecutor(1, 1, nil)
	svc := NewTaskService(st, executor)

	original := task.Task{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusRunning,
		Command:     "false",
		Output:      "partial output",
		ErrorMsg:    "command failed",
		Attempts:    3,
		MaxAttempts: 3,
	}
	seedTasks(t, st, []task.Task{original})

	err := svc.HandleResult(Event{
		Type:     EventResult,
		TaskID:   1,
		Output:   "partial output",
		ErrorMsg: "command failed",
	})
	if err != nil {
		t.Fatalf("HandleResult() error = %v", err)
	}

	tasks, err := st.Load()
	if err != nil {
		t.Fatalf("load tasks: %v", err)
	}

	got := tasks[0]
	if got.Status != task.StatusFailed {
		t.Fatalf("status = %s, want %s", got.Status, task.StatusFailed)
	}
}

func TestResumeQueuedTasksSubmitsQueuedTasks(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := &Executor{
		taskCh: make(chan task.Task, 2),
		state:  ExecutorRunning,
	}
	svc := NewTaskService(st, executor)

	seedTasks(t, st, []task.Task{
		{
			ID:          1,
			Title:       "queued task",
			Status:      task.StatusQueued,
			Command:     "echo ok",
			Attempts:    1,
			MaxAttempts: 3,
		},
		{
			ID:          2,
			Title:       "ready task",
			Status:      task.StatusReady,
			Command:     "echo later",
			MaxAttempts: 3,
		},
	})

	if err := svc.ResumeQueuedTasks(); err != nil {
		t.Fatalf("ResumeQueuedTasks() error = %v", err)
	}

	select {
	case queued := <-executor.taskCh:
		if queued.ID != 1 {
			t.Fatalf("queued task id = %d, want 1", queued.ID)
		}
		if queued.Status != task.StatusQueued {
			t.Fatalf("queued task status = %s, want %s", queued.Status, task.StatusQueued)
		}
	case <-time.After(time.Second):
		t.Fatal("expected queued task to be submitted")
	}

	select {
	case extra := <-executor.taskCh:
		t.Fatalf("unexpected extra queued task: %+v", extra)
	default:
	}
}

func TestResumeQueuedTasksKeepsQueuedStateWhenSubmitFails(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := NewExecutor(1, 1, nil)
	svc := NewTaskService(st, executor)

	seedTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "queued task",
		Status:      task.StatusQueued,
		Command:     "echo ok",
		ErrorMsg:    "previous error",
		Attempts:    1,
		MaxAttempts: 3,
	}})

	err := svc.ResumeQueuedTasks()
	if err == nil || !strings.Contains(err.Error(), "executor not started") {
		t.Fatalf("ResumeQueuedTasks() error = %v, want executor-not-started failure", err)
	}

	tasks, loadErr := st.Load()
	if loadErr != nil {
		t.Fatalf("load tasks: %v", loadErr)
	}

	if tasks[0].Status != task.StatusQueued {
		t.Fatalf("status = %s, want %s", tasks[0].Status, task.StatusQueued)
	}
	if !strings.Contains(tasks[0].ErrorMsg, "previous error") || !strings.Contains(tasks[0].ErrorMsg, "resume dispatch failed") {
		t.Fatalf("error_msg = %q, want preserved error plus resume failure", tasks[0].ErrorMsg)
	}
}

func TestRunTaskQueuesReadyTaskWithoutSubmitting(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := NewTaskService(st, nil)

	original := task.Task{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusReady,
		Command:     "echo ok",
		Output:      "old output",
		ErrorMsg:    "old error",
		MaxAttempts: task.DefaultMaxAttempts,
	}
	seedTasks(t, st, []task.Task{original})

	queuedTask, err := svc.RunTask(1)
	if err != nil {
		t.Fatalf("RunTask() error = %v", err)
	}

	tasks, err := st.Load()
	if err != nil {
		t.Fatalf("load tasks: %v", err)
	}

	if len(tasks) != 1 {
		t.Fatalf("tasks count = %d, want 1", len(tasks))
	}

	got := tasks[0]
	if got.Status != task.StatusQueued {
		t.Fatalf("status = %s, want %s", got.Status, task.StatusQueued)
	}
	if got.Attempts != original.Attempts {
		t.Fatalf("attempts = %d, want %d", got.Attempts, original.Attempts)
	}
	if got.Output != "" {
		t.Fatalf("output = %q, want cleared output", got.Output)
	}
	if got.ErrorMsg != "" {
		t.Fatalf("error_msg = %q, want cleared error", got.ErrorMsg)
	}
	if queuedTask.Status != task.StatusQueued {
		t.Fatalf("returned status = %s, want %s", queuedTask.Status, task.StatusQueued)
	}
}
