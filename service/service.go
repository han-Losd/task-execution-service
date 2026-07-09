package service

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"todo/observability"
	"todo/store"
	"todo/task"
)

type TaskStore interface {
	Create(task.Task) (task.Task, error)
	GetByID(int) (task.Task, error)
	List() ([]task.Task, error)
	UpdateTask(task.Task) (task.Task, error)
	Delete(int) error
	ListPending() ([]task.Task, error)
	RecoverInterruptedTasks() error
	MarkPending(int, string, store.PendingPatch) (task.Task, error)
	MarkQueued(int) (task.Task, error)
	MarkRunning(int) (task.Task, error)
	MarkFailed(int, string, string) (task.Task, error)
	CompleteTask(int, string, string, string, string, *time.Time) (task.Task, error)
}

type Service struct {
	store    TaskStore
	executor *Executor

	pendingDispatchNotifier func(int)
	logger                  *slog.Logger
	metrics                 *observability.Metrics
}

const recoveredRunningMsg = "recovered from interrupted execution"

type DispatchResult int

const (
	DispatchQueued DispatchResult = iota
	DispatchPending
	DispatchFailed
)

func NewTaskService(st TaskStore, executor *Executor) *Service {
	return &Service{
		store:    st,
		executor: executor,
		logger:   slog.Default(),
	}
}

func (s *Service) SetPendingDispatchNotifier(notify func(int)) {
	s.pendingDispatchNotifier = notify
}

func (s *Service) SetLogger(logger *slog.Logger) {
	if logger == nil {
		return
	}

	s.logger = logger
}

func (s *Service) SetMetrics(metrics *observability.Metrics) {
	s.metrics = metrics
}

func (s *Service) checkExecutorAvailableForSubmit(id int) error {
	if s.pendingDispatchNotifier == nil {
		return nil
	}

	if err := s.executor.DispatchAvailability(); err != nil {
		switch {
		case errors.Is(err, ErrExecutorNotStarted):
			return errorf(ErrUnavailable, fmt.Sprintf("submit task %d: executor not started", id))
		case errors.Is(err, ErrExecutorStopping):
			return errorf(ErrUnavailable, fmt.Sprintf("submit task %d: executor stopping", id))
		case errors.Is(err, ErrExecutorStopped):
			return errorf(ErrUnavailable, fmt.Sprintf("submit task %d: executor stopped", id))
		default:
			return fmt.Errorf("submit task %d: %w", id, err)
		}
	}

	return nil
}

func (s *Service) AddTask(title, command string) (task.Task, error) {
	startedAt := time.Now()
	if title == "" {
		s.recordTaskOperation("add", "invalid_argument")
		return task.Task{}, errorf(ErrInvalidArgument, "add task: title is required")
	}

	newTask, err := s.store.Create(task.Task{
		Title:       title,
		Type:        task.TaskTypeCommand,
		Command:     command,
		Status:      task.StatusReady,
		MaxAttempts: task.DefaultMaxAttempts,
	})
	if err != nil {
		s.recordTaskOperation("add", "error")
		return task.Task{}, fmt.Errorf("add task: %w", err)
	}

	s.recordTaskOperation("add", "success")
	s.logTask("task created", newTask, "duration_ms", time.Since(startedAt).Milliseconds())
	return newTask, nil
}

func (s *Service) CreateTasksExport(title string, autoSubmit bool) (task.Task, error) {
	startedAt := time.Now()
	if title == "" {
		title = "export task report"
	}

	newTask, err := s.store.Create(task.Task{
		Title:       title,
		Type:        task.TaskTypeExportTasks,
		Status:      task.StatusReady,
		MaxAttempts: task.DefaultMaxAttempts,
	})
	if err != nil {
		s.recordTaskOperation("create_export", "error")
		return task.Task{}, fmt.Errorf("create tasks export: %w", err)
	}

	s.recordTaskOperation("create_export", "success")
	s.logTask("tasks export created", newTask, "duration_ms", time.Since(startedAt).Milliseconds())
	if !autoSubmit {
		return newTask, nil
	}

	submittedTask, err := s.SubmitTask(newTask.ID)
	if err != nil {
		s.recordTaskOperation("create_export", "error")
		return task.Task{}, fmt.Errorf("create tasks export: auto submit task %d: %w", newTask.ID, err)
	}

	return submittedTask, nil
}

func (s *Service) ListTasks() ([]task.Task, error) {
	tasks, err := s.store.List()
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	for i := range tasks {
		task.ApplyRetryDefaults(&tasks[i])
	}

	return tasks, nil
}

func (s *Service) GetTask(id int) (task.Task, error) {
	current, err := s.store.GetByID(id)
	if err != nil {
		if errors.Is(err, store.ErrTaskNotFound) {
			return task.Task{}, errorf(ErrNotFound, fmt.Sprintf("get task %d: not found", id))
		}
		return task.Task{}, fmt.Errorf("get task %d: %w", id, err)
	}

	task.ApplyRetryDefaults(&current)
	return current, nil
}

func (s *Service) DeleteTask(id int) error {
	current, err := s.store.GetByID(id)
	if err != nil {
		s.recordTaskOperation("delete", "error")
		if errors.Is(err, store.ErrTaskNotFound) {
			return errorf(ErrNotFound, fmt.Sprintf("delete task %d: not found", id))
		}
		return fmt.Errorf("delete task %d: %w", id, err)
	}

	task.ApplyRetryDefaults(&current)
	if task.IsActiveStatus(current.Status) {
		s.recordTaskOperation("delete", "conflict")
		return errorf(ErrConflict, fmt.Sprintf("delete task %d: cannot delete active task in status %s", id, current.Status))
	}

	if err := s.store.Delete(id); err != nil {
		s.recordTaskOperation("delete", "error")
		if errors.Is(err, store.ErrTaskNotFound) {
			return errorf(ErrNotFound, fmt.Sprintf("delete task %d: not found", id))
		}
		return fmt.Errorf("delete task %d: %w", id, err)
	}

	s.recordTaskOperation("delete", "success")
	s.logger.Info("task deleted", "task_id", id)
	return nil
}

// RecoverTasks 会把上次中断时停在 queued/running 的任务改回 pending，
// 由当前 runtime 决定是否在重启后重新派发。
func (s *Service) RecoverTasks() error {
	err := s.store.RecoverInterruptedTasks()
	if err != nil {
		s.recordTaskOperation("recover", "error")
		return err
	}

	s.recordTaskOperation("recover", "success")
	return nil
}

// ResumePendingTasks 会重新尝试派发那些在当前 runtime 可用前
// 就已经处于 pending 的任务。
func (s *Service) ResumePendingTasks() error {
	tasks, err := s.store.ListPending()
	if err != nil {
		s.recordTaskOperation("resume_pending", "error")
		return fmt.Errorf("resume pending tasks: %w", err)
	}

	for _, current := range tasks {
		task.ApplyRetryDefaults(&current)
		if current.Status != task.StatusPending {
			continue
		}

		if s.pendingDispatchNotifier != nil {
			s.pendingDispatchNotifier(current.ID)
			continue
		}

		if _, _, err := s.DispatchPendingTask(current.ID); err != nil {
			s.recordTaskOperation("resume_pending", "error")
			return fmt.Errorf("resume pending task %d: %w", current.ID, err)
		}
	}

	s.recordTaskOperation("resume_pending", "success")
	return nil
}

// SubmitTask 用来接受一次执行请求。
// 在 runtime 模式下，它会先确认 executor 至少还能接单；
// 请求被接受后，任务进入 pending，具体何时真正派发由 runtime dispatcher 决定。
func (s *Service) SubmitTask(id int) (task.Task, error) {
	startedAt := time.Now()
	if err := s.checkExecutorAvailableForSubmit(id); err != nil {
		s.recordTaskOperation("submit", "unavailable")
		return task.Task{}, err
	}

	pendingTask, err := s.prepareTaskRun("submit", id, s.checkSubmitTask(id))
	if err != nil {
		s.recordTaskOperation("submit", "error")
		return task.Task{}, err
	}

	if s.pendingDispatchNotifier != nil {
		s.pendingDispatchNotifier(id)
	}

	s.recordTaskOperation("submit", "success")
	s.logTask("task submitted", pendingTask, "duration_ms", time.Since(startedAt).Milliseconds())
	return pendingTask, nil
}

// DispatchPendingTask 尝试把一个 pending 任务交给 executor。
// 成功时任务会进入 queued；如果当前不能派发，任务会根据 executor 状态
// 保持 pending 或直接变成 failed。
func (s *Service) DispatchPendingTask(id int) (task.Task, DispatchResult, error) {
	current, err := s.store.GetByID(id)
	if err != nil {
		s.recordTaskOperation("dispatch_pending", "error")
		return task.Task{}, DispatchPending, s.mapStoreLookupError("dispatch", id, err)
	}

	if task.RequiresCommand(current) && current.Command == "" {
		s.recordTaskOperation("dispatch_pending", "conflict")
		return task.Task{}, DispatchPending, errorf(ErrConflict, fmt.Sprintf("dispatch task %d: command is empty", id))
	}

	task.ApplyRetryDefaults(&current)
	if current.Status != task.StatusPending {
		s.recordTaskOperation("dispatch_pending", "conflict")
		return task.Task{}, DispatchPending, errorf(ErrConflict, fmt.Sprintf("dispatch task %d: unexpected status %s", id, current.Status))
	}

	queuedTask, err := s.store.MarkQueued(id)
	if err != nil {
		s.recordTaskOperation("dispatch_pending", "error")
		return task.Task{}, DispatchPending, s.mapStoreTransitionError("dispatch", id, err, task.StatusPending)
	}
	s.recordTaskTransition(task.StatusPending, task.StatusQueued)
	s.logTask("task dispatched to executor queue", queuedTask)

	if err := s.submitTask(queuedTask); err != nil {
		switch {
		case errors.Is(err, ErrTaskQueueFull):
			s.recordTaskOperation("dispatch_pending", "pending")
			pendingTask, updateErr := s.moveQueuedTaskAfterDispatch(id, task.StatusPending, "dispatch failed", err)
			if updateErr != nil {
				return task.Task{}, DispatchPending, fmt.Errorf("dispatch task %d: submit failed: %v, update failed: %v", id, err, updateErr)
			}
			return pendingTask, DispatchPending, nil
		case errors.Is(err, ErrExecutorNotStarted), errors.Is(err, ErrExecutorStopping), errors.Is(err, ErrExecutorStopped):
			s.recordTaskOperation("dispatch_pending", "failed")
			failedTask, updateErr := s.moveQueuedTaskAfterDispatch(id, task.StatusFailed, "dispatch failed", err)
			if updateErr != nil {
				return task.Task{}, DispatchFailed, fmt.Errorf("dispatch task %d: submit failed: %v, update failed: %v", id, err, updateErr)
			}
			return failedTask, DispatchFailed, nil
		default:
			s.recordTaskOperation("dispatch_pending", "error")
			if _, updateErr := s.moveQueuedTaskAfterDispatch(id, task.StatusPending, "dispatch failed", err); updateErr != nil {
				return task.Task{}, DispatchPending, fmt.Errorf("dispatch task %d: submit failed: %v, update failed: %v", id, err, updateErr)
			}
			return task.Task{}, DispatchPending, fmt.Errorf("dispatch task %d: %w", id, err)
		}
	}

	s.recordTaskOperation("dispatch_pending", "queued")
	return queuedTask, DispatchQueued, nil
}

func (s *Service) prepareTaskRun(action string, id int, validate func(*task.Task) error) (task.Task, error) {
	current, err := s.store.GetByID(id)
	if err != nil {
		return task.Task{}, s.mapStoreLookupError(action, id, err)
	}

	if task.RequiresCommand(current) && current.Command == "" {
		return task.Task{}, errorf(ErrConflict, fmt.Sprintf("%s task %d: command is empty", action, id))
	}

	task.ApplyRetryDefaults(&current)
	if err := validate(&current); err != nil {
		return task.Task{}, err
	}

	pendingTask, err := s.store.MarkPending(id, current.Status, store.PendingPatch{
		ClearOutput:   true,
		ClearError:    true,
		ResetAttempts: true,
	})
	if err != nil {
		return task.Task{}, s.mapStoreTransitionError(action, id, err, current.Status)
	}

	return pendingTask, nil
}

func (s *Service) checkSubmitTask(id int) func(*task.Task) error {
	return func(t *task.Task) error {
		switch t.Status {
		case task.StatusReady:
			t.Attempts = 0
			return nil
		case task.StatusPending:
			return errorf(ErrConflict, fmt.Sprintf("submit task %d: already pending", id))
		case task.StatusQueued:
			return errorf(ErrConflict, fmt.Sprintf("submit task %d: already queued", id))
		case task.StatusRunning:
			return errorf(ErrConflict, fmt.Sprintf("submit task %d: already running", id))
		case task.StatusSucceeded:
			return errorf(ErrConflict, fmt.Sprintf("submit task %d: already finished", id))
		case task.StatusFailed:
			return errorf(ErrConflict, fmt.Sprintf("submit task %d: failed task is terminal, reset it to ready before resubmitting", id))
		default:
			return errorf(ErrConflict, fmt.Sprintf("submit task %d: unknown status %s", id, t.Status))
		}
	}
}

func (s *Service) submitTask(taskToDispatch task.Task) error {
	if s.executor == nil {
		return ErrExecutorNotStarted
	}

	return s.executor.Submit(taskToDispatch)
}

func (s *Service) moveQueuedTaskAfterDispatch(id int, targetStatus string, action string, dispatchErr error) (task.Task, error) {
	if targetStatus == task.StatusPending {
		updatedTask, err := s.store.MarkPending(id, task.StatusQueued, store.PendingPatch{
			ErrorMsg:    fmt.Sprintf("%s: %v", action, dispatchErr),
			AppendError: true,
		})
		if err != nil {
			return task.Task{}, s.mapStoreTransitionError(action, id, err, task.StatusQueued)
		}
		s.recordTaskTransition(task.StatusQueued, task.StatusPending)
		s.logTask("task moved back to pending after dispatch failure", updatedTask, "reason", dispatchErr.Error())
		return updatedTask, nil
	}

	if targetStatus == task.StatusFailed {
		updatedTask, err := s.store.MarkFailed(id, task.StatusQueued, fmt.Sprintf("%s: %v", action, dispatchErr))
		if err != nil {
			return task.Task{}, s.mapStoreTransitionError(action, id, err, task.StatusQueued)
		}
		s.recordTaskTransition(task.StatusQueued, task.StatusFailed)
		s.logTask("task marked failed after dispatch failure", updatedTask, "reason", dispatchErr.Error())
		return updatedTask, nil
	}

	return task.Task{}, fmt.Errorf("%s task %d: unsupported target status %s", action, id, targetStatus)
}

func (s *Service) FailPendingTask(id int, reason string) (task.Task, error) {
	current, err := s.store.GetByID(id)
	if err != nil {
		s.recordTaskOperation("fail_pending", "error")
		return task.Task{}, s.mapStoreLookupError("fail pending", id, err)
	}

	if current.Status != task.StatusPending {
		return current, nil
	}

	failedTask, err := s.store.MarkFailed(id, task.StatusPending, reason)
	if err != nil {
		s.recordTaskOperation("fail_pending", "error")
		return task.Task{}, s.mapStoreTransitionError("fail pending", id, err, task.StatusPending)
	}

	s.recordTaskOperation("fail_pending", "success")
	s.recordTaskTransition(task.StatusPending, task.StatusFailed)
	s.logTask("pending task marked failed", failedTask, "reason", reason)
	return failedTask, nil
}

func (s *Service) HandleEvent(event Event) error {
	s.recordExecutorEvent(event.Type)
	switch event.Type {
	case EventStart:
		return s.HandleStart(event)
	case EventResult:
		return s.HandleResult(event)
	default:
		return fmt.Errorf("unknown event type %q", event.Type)
	}
}

func (s *Service) HandleStart(event Event) error {
	_, err := s.store.MarkRunning(event.TaskID)
	if err != nil {
		if errors.Is(err, store.ErrTaskNotFound) {
			return fmt.Errorf("handle start task %d: not found", event.TaskID)
		}
		if errors.Is(err, store.ErrStatusConflict) {
			current, lookupErr := s.store.GetByID(event.TaskID)
			if lookupErr == nil {
				return fmt.Errorf("handle start task %d: unexpected status %s", event.TaskID, current.Status)
			}
		}
		return err
	}

	s.recordTaskTransition(task.StatusQueued, task.StatusRunning)
	s.logger.Info("task execution started", "task_id", event.TaskID)
	return nil
}

func (s *Service) HandleResult(event Event) error {
	current, err := s.store.GetByID(event.TaskID)
	if err != nil {
		if errors.Is(err, store.ErrTaskNotFound) {
			return fmt.Errorf("handle result task %d: not found", event.TaskID)
		}
		return err
	}

	if current.Status != task.StatusRunning {
		return fmt.Errorf("handle result task %d: unexpected status %s", event.TaskID, current.Status)
	}

	task.ApplyRetryDefaults(&current)
	nextStatus := task.StatusSucceeded
	if event.ErrorMsg != "" {
		if current.Attempts < current.MaxAttempts {
			nextStatus = task.StatusPending
		} else {
			nextStatus = task.StatusFailed
		}
	}

	finishedAt := time.Now().UTC()
	updatedTask, err := s.store.CompleteTask(event.TaskID, nextStatus, event.Output, event.ErrorMsg, event.ResultPath, &finishedAt)
	if err != nil {
		if errors.Is(err, store.ErrTaskNotFound) {
			return fmt.Errorf("handle result task %d: not found", event.TaskID)
		}
		if errors.Is(err, store.ErrStatusConflict) {
			latest, lookupErr := s.store.GetByID(event.TaskID)
			if lookupErr == nil {
				return fmt.Errorf("handle result task %d: unexpected status %s", event.TaskID, latest.Status)
			}
		}
		return err
	}

	s.recordTaskTransition(task.StatusRunning, updatedTask.Status)
	s.logTask(
		"task execution completed",
		updatedTask,
		"result_error", event.ErrorMsg,
	)

	if updatedTask.Status != task.StatusPending {
		return nil
	}

	if s.pendingDispatchNotifier != nil {
		s.pendingDispatchNotifier(updatedTask.ID)
		return nil
	}

	_, _, err = s.DispatchPendingTask(updatedTask.ID)
	return err
}

func (s *Service) UpdateTask(id int, title, statusText, command string) (task.Task, error) {
	current, err := s.store.GetByID(id)
	if err != nil {
		s.recordTaskOperation("update", "error")
		return task.Task{}, s.mapStoreLookupError("update", id, err)
	}

	task.ApplyRetryDefaults(&current)

	if title != "" {
		current.Title = title
	}

	if statusText != "" {
		if statusText != task.StatusReady {
			s.recordTaskOperation("update", "invalid_argument")
			return task.Task{}, errorf(ErrInvalidArgument, fmt.Sprintf("update task %d: status %q cannot be set manually", id, statusText))
		}

		if task.IsActiveStatus(current.Status) {
			s.recordTaskOperation("update", "conflict")
			return task.Task{}, errorf(ErrConflict, fmt.Sprintf("update task %d: cannot reset active task in status %s", id, current.Status))
		}

		current.Status = task.StatusReady
		current.Attempts = 0
		current.Output = ""
		current.ErrorMsg = ""
		current.ResultPath = ""
		current.FinishedAt = nil
	}

	if command != "" {
		if task.IsActiveStatus(current.Status) {
			s.recordTaskOperation("update", "conflict")
			return task.Task{}, errorf(ErrConflict, fmt.Sprintf("update task %d: cannot change command while task is %s", id, current.Status))
		}

		if current.Command != command {
			current.Attempts = 0
			current.Output = ""
			current.ErrorMsg = ""
			current.ResultPath = ""
			current.FinishedAt = nil
			if task.IsFinishedStatus(current.Status) {
				current.Status = task.StatusReady
			}
		}

		current.Command = command
	}

	updatedTask, err := s.store.UpdateTask(current)
	if err != nil {
		s.recordTaskOperation("update", "error")
		return task.Task{}, fmt.Errorf("update task %d: %w", id, err)
	}

	s.recordTaskOperation("update", "success")
	s.logTask("task updated", updatedTask)
	return updatedTask, nil
}

func (s *Service) mapStoreLookupError(action string, id int, err error) error {
	if errors.Is(err, store.ErrTaskNotFound) {
		return errorf(ErrNotFound, fmt.Sprintf("%s task %d: not found", action, id))
	}

	return fmt.Errorf("%s task %d: %w", action, id, err)
}

func (s *Service) mapStoreTransitionError(action string, id int, err error, expectedStatus string) error {
	if errors.Is(err, store.ErrTaskNotFound) {
		return errorf(ErrNotFound, fmt.Sprintf("%s task %d: not found", action, id))
	}
	if errors.Is(err, store.ErrStatusConflict) {
		current, lookupErr := s.store.GetByID(id)
		if lookupErr == nil {
			return errorf(ErrConflict, fmt.Sprintf("%s task %d: unexpected status %s", action, id, current.Status))
		}
		return errorf(ErrConflict, fmt.Sprintf("%s task %d: expected status %s", action, id, expectedStatus))
	}

	return fmt.Errorf("%s task %d: %w", action, id, err)
}

func (s *Service) logTask(message string, current task.Task, args ...any) {
	if s.logger == nil {
		return
	}

	baseArgs := []any{
		"task_id", current.ID,
		"status", current.Status,
		"attempts", current.Attempts,
		"max_attempts", current.MaxAttempts,
	}
	baseArgs = append(baseArgs, args...)
	s.logger.Info(message, baseArgs...)
}

func (s *Service) recordTaskOperation(operation, result string) {
	if s.metrics != nil {
		s.metrics.RecordTaskOperation(operation, result)
	}
}

func (s *Service) recordTaskTransition(from, to string) {
	if s.metrics != nil {
		s.metrics.RecordTaskTransition(from, to)
	}
}

func (s *Service) recordExecutorEvent(eventType string) {
	if s.metrics != nil {
		s.metrics.RecordExecutorEvent(eventType)
	}
}
