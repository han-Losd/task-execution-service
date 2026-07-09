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
	// 活跃中的任务不能删除；这里把 pending/queued/running 三种状态逐个跑一遍。
	for _, status := range []string{task.StatusPending, task.StatusQueued, task.StatusRunning} {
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

func TestCreateTasksExportCreatesReadyTaskByDefault(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := NewTaskService(st, NewExecutor(1, 1, nil))

	created, err := svc.CreateTasksExport("daily export", false)
	if err != nil {
		t.Fatalf("CreateTasksExport() error = %v", err)
	}

	if created.Type != task.TaskTypeExportTasks {
		t.Fatalf("type = %s, want %s", created.Type, task.TaskTypeExportTasks)
	}
	if created.Status != task.StatusReady {
		t.Fatalf("status = %s, want %s", created.Status, task.StatusReady)
	}
}

func TestCreateTasksExportAutoSubmitsWhenRequested(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := NewExecutor(1, 1, nil)
	svc := NewTaskService(st, executor)

	created, err := svc.CreateTasksExport("daily export", true)
	if err != nil {
		t.Fatalf("CreateTasksExport() error = %v", err)
	}

	if created.Type != task.TaskTypeExportTasks {
		t.Fatalf("type = %s, want %s", created.Type, task.TaskTypeExportTasks)
	}
	if created.Status != task.StatusPending {
		t.Fatalf("status = %s, want %s", created.Status, task.StatusPending)
	}
}

func TestRecoverTasksMovesInterruptedActiveTasksToPending(t *testing.T) {
	// 模拟上次进程中断后遗留在 running/queued 的任务，恢复时都应回到 pending。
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

	if tasks[0].Status != task.StatusPending {
		t.Fatalf("running task status = %s, want %s", tasks[0].Status, task.StatusPending)
	}
	if tasks[0].Attempts != 1 {
		t.Fatalf("running task attempts = %d, want 1", tasks[0].Attempts)
	}
	if !strings.Contains(tasks[0].ErrorMsg, recoveredRunningMsg) {
		t.Fatalf("running task error = %q, want recovery marker", tasks[0].ErrorMsg)
	}

	if tasks[1].Status != task.StatusPending {
		t.Fatalf("queued task status = %s, want %s", tasks[1].Status, task.StatusPending)
	}
	if tasks[1].Attempts != 2 {
		t.Fatalf("queued task attempts = %d, want 2", tasks[1].Attempts)
	}
}

func TestRecoverTasksIsIdempotentWhenNoRunningTasksRemain(t *testing.T) {
	// 验证恢复逻辑在没有中断任务时重复执行也不会继续污染已有错误信息。
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := NewTaskService(st, NewExecutor(1, 1, nil))

	seedTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "pending task",
		Status:      task.StatusPending,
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
	// 首次失败但仍有重试次数时，任务应重新入队，而不是直接标记失败。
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

func TestHandleResultMarksFailedWhenRetryDispatchCannotProceed(t *testing.T) {
	// 需要重试但 executor 无法继续接单时，任务应终止为 failed，
	// 避免停在假活跃状态。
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
	if got.Status != task.StatusFailed {
		t.Fatalf("status = %s, want %s", got.Status, task.StatusFailed)
	}
	if got.Attempts != original.Attempts {
		t.Fatalf("attempts = %d, want %d", got.Attempts, original.Attempts)
	}
	if got.Output != original.Output {
		t.Fatalf("output = %q, want %q", got.Output, original.Output)
	}
	if !strings.Contains(got.ErrorMsg, original.ErrorMsg) || !strings.Contains(got.ErrorMsg, "dispatch failed") {
		t.Fatalf("error_msg = %q, want original failure plus requeue dispatch failure", got.ErrorMsg)
	}
}

func TestHandleResultMarksFailedWhenAttemptsExhausted(t *testing.T) {
	// 验证任务达到最大重试次数后会直接进入 failed，而不是继续重排队。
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

func TestResumePendingTasksSubmitsPendingTasks(t *testing.T) {
	// 验证恢复 pending 任务时只会提交待派发任务，不会误提交其他状态。
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := &Executor{
		taskCh: make(chan task.Task, 2),
		state:  ExecutorRunning,
	}
	svc := NewTaskService(st, executor)

	seedTasks(t, st, []task.Task{
		{
			ID:          1,
			Title:       "pending task",
			Status:      task.StatusPending,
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

	if err := svc.ResumePendingTasks(); err != nil {
		t.Fatalf("ResumePendingTasks() error = %v", err)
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

func TestResumePendingTasksMarksFailedWhenExecutorIsUnavailable(t *testing.T) {
	// 验证 executor 不可用时，恢复中的 pending 任务会被标记为 failed 并保留上下文错误。
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := NewExecutor(1, 1, nil)
	svc := NewTaskService(st, executor)

	seedTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "pending task",
		Status:      task.StatusPending,
		Command:     "echo ok",
		ErrorMsg:    "previous error",
		Attempts:    1,
		MaxAttempts: 3,
	}})

	err := svc.ResumePendingTasks()
	if err != nil {
		t.Fatalf("ResumePendingTasks() error = %v", err)
	}

	tasks, loadErr := st.Load()
	if loadErr != nil {
		t.Fatalf("load tasks: %v", loadErr)
	}

	if tasks[0].Status != task.StatusFailed {
		t.Fatalf("status = %s, want %s", tasks[0].Status, task.StatusFailed)
	}
	if !strings.Contains(tasks[0].ErrorMsg, "previous error") || !strings.Contains(tasks[0].ErrorMsg, "dispatch failed") {
		t.Fatalf("error_msg = %q, want preserved error plus resume failure", tasks[0].ErrorMsg)
	}
}

func TestSubmitTaskMarksReadyTaskPending(t *testing.T) {
	// 验证 ready 任务提交执行请求后会切到 pending，并清空上一次执行遗留输出。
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

	pendingTask, err := svc.SubmitTask(1)
	if err != nil {
		t.Fatalf("SubmitTask() error = %v", err)
	}

	tasks, err := st.Load()
	if err != nil {
		t.Fatalf("load tasks: %v", err)
	}

	if len(tasks) != 1 {
		t.Fatalf("tasks count = %d, want 1", len(tasks))
	}

	got := tasks[0]
	if got.Status != task.StatusPending {
		t.Fatalf("status = %s, want %s", got.Status, task.StatusPending)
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
	if pendingTask.Status != task.StatusPending {
		t.Fatalf("returned status = %s, want %s", pendingTask.Status, task.StatusPending)
	}
}

func TestSubmitTaskReturnsUnavailableWhenRuntimeCannotDispatch(t *testing.T) {
	// 挂了 runtime dispatcher 的服务在 executor 不可用时应直接报不可用，
	// 并保持任务为 ready。
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := NewExecutor(1, 1, nil)
	svc := NewTaskService(st, executor)
	svc.SetPendingDispatchNotifier(func(int) {})

	seedTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusReady,
		Command:     "echo ok",
		MaxAttempts: task.DefaultMaxAttempts,
	}})

	_, err := svc.SubmitTask(1)
	if err == nil || !IsCode(err, ErrUnavailable) {
		t.Fatalf("SubmitTask() error = %v, want unavailable", err)
	}

	tasks, loadErr := st.Load()
	if loadErr != nil {
		t.Fatalf("load tasks: %v", loadErr)
	}

	if tasks[0].Status != task.StatusReady {
		t.Fatalf("status = %s, want %s", tasks[0].Status, task.StatusReady)
	}
}

func TestSubmitTaskRejectsTaskAlreadyInActiveLifecycle(t *testing.T) {
	// 验证已经处在活跃生命周期中的任务不能重复提交执行请求。
	for _, status := range []string{task.StatusPending, task.StatusQueued, task.StatusRunning} {
		t.Run(status, func(t *testing.T) {
			st := store.NewFileStore(t.TempDir() + "/tasks.json")
			svc := NewTaskService(st, nil)

			seedTasks(t, st, []task.Task{{
				ID:          1,
				Title:       "demo",
				Status:      status,
				Command:     "echo ok",
				MaxAttempts: task.DefaultMaxAttempts,
			}})

			_, err := svc.SubmitTask(1)
			if err == nil || !strings.Contains(err.Error(), "already") {
				t.Fatalf("SubmitTask() error = %v, want already-active rejection", err)
			}

			tasks, loadErr := st.Load()
			if loadErr != nil {
				t.Fatalf("load tasks: %v", loadErr)
			}

			if tasks[0].Status != status {
				t.Fatalf("status after failed resubmit = %s, want %s", tasks[0].Status, status)
			}
		})
	}
}

func TestDispatchPendingTaskLeavesTaskPendingWhenQueueIsFull(t *testing.T) {
	// 验证派发时如果队列已满，任务会退回 pending 并记录排队失败原因。
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := &Executor{
		taskCh: make(chan task.Task),
		state:  ExecutorRunning,
	}
	svc := NewTaskService(st, executor)

	seedTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "pending task",
		Status:      task.StatusPending,
		Command:     "echo ok",
		MaxAttempts: task.DefaultMaxAttempts,
	}})

	current, result, err := svc.DispatchPendingTask(1)
	if err != nil {
		t.Fatalf("DispatchPendingTask() error = %v", err)
	}

	if result != DispatchPending {
		t.Fatalf("dispatch result = %v, want %v", result, DispatchPending)
	}
	if current.Status != task.StatusPending {
		t.Fatalf("returned status = %s, want %s", current.Status, task.StatusPending)
	}
	if !strings.Contains(current.ErrorMsg, ErrTaskQueueFull.Error()) {
		t.Fatalf("error_msg = %q, want queue-full marker", current.ErrorMsg)
	}

	tasks, loadErr := st.Load()
	if loadErr != nil {
		t.Fatalf("load tasks: %v", loadErr)
	}

	if tasks[0].Status != task.StatusPending {
		t.Fatalf("stored status = %s, want %s", tasks[0].Status, task.StatusPending)
	}
	if !strings.Contains(tasks[0].ErrorMsg, ErrTaskQueueFull.Error()) {
		t.Fatalf("stored error_msg = %q, want queue-full marker", tasks[0].ErrorMsg)
	}
}

func TestRecoverThenResumePendingTasksRequeuesInterruptedTask(t *testing.T) {
	// 验证中断任务在 recover 后会在 resume 阶段重新入队继续执行。
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := &Executor{
		taskCh: make(chan task.Task, 1),
		state:  ExecutorRunning,
	}
	svc := NewTaskService(st, executor)

	seedTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "interrupted task",
		Status:      task.StatusRunning,
		Command:     "echo ok",
		Attempts:    1,
		MaxAttempts: task.DefaultMaxAttempts,
	}})

	if err := svc.RecoverTasks(); err != nil {
		t.Fatalf("RecoverTasks() error = %v", err)
	}

	if err := svc.ResumePendingTasks(); err != nil {
		t.Fatalf("ResumePendingTasks() error = %v", err)
	}

	tasks, loadErr := st.Load()
	if loadErr != nil {
		t.Fatalf("load tasks: %v", loadErr)
	}

	if tasks[0].Status != task.StatusQueued {
		t.Fatalf("stored status = %s, want %s", tasks[0].Status, task.StatusQueued)
	}
	if !strings.Contains(tasks[0].ErrorMsg, recoveredRunningMsg) {
		t.Fatalf("error_msg = %q, want recovery marker preserved", tasks[0].ErrorMsg)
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
		t.Fatal("expected recovered task to be requeued")
	}
}
