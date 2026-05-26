package service

import (
	"errors"
	"fmt"

	"todo/store"
	"todo/task"
)

type Service struct {
	store    *store.Store
	executor *Executor

	pendingDispatchNotifier func(int)
}

const recoveredRunningMsg = "recovered from interrupted execution"

type DispatchResult int

const (
	DispatchQueued DispatchResult = iota
	DispatchPending
	DispatchFailed
)

func NewTaskService(st *store.Store, executor *Executor) *Service {
	return &Service{
		store:    st,
		executor: executor,
	}
}

func (s *Service) SetPendingDispatchNotifier(notify func(int)) {
	s.pendingDispatchNotifier = notify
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
	if title == "" {
		return task.Task{}, errorf(ErrInvalidArgument, "add task: title is required")
	}

	var newTask task.Task
	if err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		newTask = task.Task{
			ID:          nextID(tasks),
			Title:       title,
			Command:     command,
			Status:      task.StatusReady,
			MaxAttempts: task.DefaultMaxAttempts,
		}

		return append(tasks, newTask), nil
	}); err != nil {
		return task.Task{}, fmt.Errorf("add task: %w", err)
	}

	return newTask, nil
}

func (s *Service) ListTasks() ([]task.Task, error) {
	tasks, err := s.store.Load()
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	for i := range tasks {
		task.ApplyRetryDefaults(&tasks[i])
	}

	return tasks, nil
}

func (s *Service) GetTask(id int) (task.Task, error) {
	tasks, err := s.store.Load()
	if err != nil {
		return task.Task{}, fmt.Errorf("get task %d: %w", id, err)
	}

	for _, t := range tasks {
		if t.ID == id {
			task.ApplyRetryDefaults(&t)
			return t, nil
		}
	}

	return task.Task{}, errorf(ErrNotFound, fmt.Sprintf("get task %d: not found", id))
}

func (s *Service) DeleteTask(id int) error {
	if err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != id {
				continue
			}

			t := tasks[i]
			task.ApplyRetryDefaults(&t)
			if task.IsActiveStatus(t.Status) {
				return nil, errorf(ErrConflict, fmt.Sprintf("delete task %d: cannot delete active task in status %s", id, t.Status))
			}

			return append(tasks[:i], tasks[i+1:]...), nil
		}

		return nil, errorf(ErrNotFound, fmt.Sprintf("delete task %d: not found", id))
	}); err != nil {
		return err
	}

	return nil
}

// RecoverTasks 会把上次中断时停在 queued/running 的任务改回 pending，
// 由当前 runtime 决定是否在重启后重新派发。
func (s *Service) RecoverTasks() error {
	return s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			task.ApplyRetryDefaults(&tasks[i])

			if tasks[i].Status != task.StatusQueued && tasks[i].Status != task.StatusRunning {
				continue
			}

			tasks[i].Status = task.StatusPending
			if tasks[i].ErrorMsg == "" {
				tasks[i].ErrorMsg = recoveredRunningMsg
			} else {
				tasks[i].ErrorMsg = fmt.Sprintf("%s; %s", tasks[i].ErrorMsg, recoveredRunningMsg)
			}
		}

		return tasks, nil
	})
}

// ResumePendingTasks 会重新尝试派发那些在当前 runtime 可用前
// 就已经处于 pending 的任务。
func (s *Service) ResumePendingTasks() error {
	tasks, err := s.store.Load()
	if err != nil {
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
			return fmt.Errorf("resume pending task %d: %w", current.ID, err)
		}
	}

	return nil
}

// SubmitTask 用来接受一次执行请求。
// 在 runtime 模式下，它会先确认 executor 至少还能接单；
// 请求被接受后，任务进入 pending，具体何时真正派发由 runtime dispatcher 决定。
func (s *Service) SubmitTask(id int) (task.Task, error) {
	if err := s.checkExecutorAvailableForSubmit(id); err != nil {
		return task.Task{}, err
	}

	pendingTask, err := s.prepareTaskRun("submit", id, s.checkSubmitTask(id))
	if err != nil {
		return task.Task{}, err
	}

	if s.pendingDispatchNotifier != nil {
		s.pendingDispatchNotifier(id)
	}

	return pendingTask, nil
}

// DispatchPendingTask 尝试把一个 pending 任务交给 executor。
// 成功时任务会进入 queued；如果当前不能派发，任务会根据 executor 状态
// 保持 pending 或直接变成 failed。
func (s *Service) DispatchPendingTask(id int) (task.Task, DispatchResult, error) {
	var queuedTask task.Task

	if err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != id {
				continue
			}

			if tasks[i].Command == "" {
				return nil, errorf(ErrConflict, fmt.Sprintf("dispatch task %d: command is empty", id))
			}

			task.ApplyRetryDefaults(&tasks[i])
			if tasks[i].Status != task.StatusPending {
				return nil, errorf(ErrConflict, fmt.Sprintf("dispatch task %d: unexpected status %s", id, tasks[i].Status))
			}

			tasks[i].Status = task.StatusQueued
			queuedTask = tasks[i]
			return tasks, nil
		}

		return nil, errorf(ErrNotFound, fmt.Sprintf("dispatch task %d: not found", id))
	}); err != nil {
		return task.Task{}, DispatchPending, err
	}

	if err := s.submitTask(queuedTask); err != nil {
		switch {
		case errors.Is(err, ErrTaskQueueFull):
			pendingTask, updateErr := s.moveQueuedTaskAfterDispatch(id, task.StatusPending, "dispatch failed", err)
			if updateErr != nil {
				return task.Task{}, DispatchPending, fmt.Errorf("dispatch task %d: submit failed: %v, update failed: %v", id, err, updateErr)
			}
			return pendingTask, DispatchPending, nil
		case errors.Is(err, ErrExecutorNotStarted), errors.Is(err, ErrExecutorStopping), errors.Is(err, ErrExecutorStopped):
			failedTask, updateErr := s.moveQueuedTaskAfterDispatch(id, task.StatusFailed, "dispatch failed", err)
			if updateErr != nil {
				return task.Task{}, DispatchFailed, fmt.Errorf("dispatch task %d: submit failed: %v, update failed: %v", id, err, updateErr)
			}
			return failedTask, DispatchFailed, nil
		default:
			if _, updateErr := s.moveQueuedTaskAfterDispatch(id, task.StatusPending, "dispatch failed", err); updateErr != nil {
				return task.Task{}, DispatchPending, fmt.Errorf("dispatch task %d: submit failed: %v, update failed: %v", id, err, updateErr)
			}
			return task.Task{}, DispatchPending, fmt.Errorf("dispatch task %d: %w", id, err)
		}
	}

	return queuedTask, DispatchQueued, nil
}

func (s *Service) prepareTaskRun(action string, id int, validate func(*task.Task) error) (task.Task, error) {
	var pendingTask task.Task

	if err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != id {
				continue
			}

			if tasks[i].Command == "" {
				return nil, errorf(ErrConflict, fmt.Sprintf("%s task %d: command is empty", action, id))
			}

			task.ApplyRetryDefaults(&tasks[i])

			if err := validate(&tasks[i]); err != nil {
				return nil, err
			}

			tasks[i].Status = task.StatusPending
			tasks[i].Output = ""
			tasks[i].ErrorMsg = ""
			pendingTask = tasks[i]
			return tasks, nil
		}

		return nil, errorf(ErrNotFound, fmt.Sprintf("%s task %d: not found", action, id))
	}); err != nil {
		return task.Task{}, err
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
	var updatedTask task.Task

	if err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != id {
				continue
			}

			if tasks[i].Status != task.StatusQueued {
				return nil, errorf(ErrConflict, fmt.Sprintf("%s task %d: found status %s", action, id, tasks[i].Status))
			}

			tasks[i].Status = targetStatus
			if tasks[i].ErrorMsg == "" {
				tasks[i].ErrorMsg = dispatchErr.Error()
			} else {
				tasks[i].ErrorMsg = fmt.Sprintf("%s; %s: %v", tasks[i].ErrorMsg, action, dispatchErr)
			}
			updatedTask = tasks[i]
			return tasks, nil
		}

		return nil, errorf(ErrNotFound, fmt.Sprintf("%s task %d: not found", action, id))
	}); err != nil {
		return task.Task{}, err
	}

	return updatedTask, nil
}

func (s *Service) FailPendingTask(id int, reason string) (task.Task, error) {
	var failedTask task.Task

	if err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != id {
				continue
			}

			if tasks[i].Status != task.StatusPending {
				failedTask = tasks[i]
				return tasks, nil
			}

			tasks[i].Status = task.StatusFailed
			if tasks[i].ErrorMsg == "" {
				tasks[i].ErrorMsg = reason
			} else {
				tasks[i].ErrorMsg = fmt.Sprintf("%s; %s", tasks[i].ErrorMsg, reason)
			}
			failedTask = tasks[i]
			return tasks, nil
		}

		return nil, errorf(ErrNotFound, fmt.Sprintf("fail pending task %d: not found", id))
	}); err != nil {
		return task.Task{}, err
	}

	return failedTask, nil
}

func (s *Service) HandleEvent(event Event) error {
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
	return s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != event.TaskID {
				continue
			}

			if tasks[i].Status != task.StatusQueued {
				return nil, fmt.Errorf("handle start task %d: unexpected status %s", event.TaskID, tasks[i].Status)
			}

			task.ApplyRetryDefaults(&tasks[i])
			tasks[i].Status = task.StatusRunning
			tasks[i].Attempts++
			return tasks, nil
		}

		return nil, fmt.Errorf("handle start task %d: not found", event.TaskID)
	})
}

func (s *Service) HandleResult(event Event) error {
	var taskToDispatchID int
	err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != event.TaskID {
				continue
			}

			if tasks[i].Status != task.StatusRunning {
				return nil, fmt.Errorf("handle result task %d: unexpected status %s", event.TaskID, tasks[i].Status)
			}

			task.ApplyRetryDefaults(&tasks[i])
			tasks[i].Output = event.Output
			tasks[i].ErrorMsg = event.ErrorMsg
			if event.ErrorMsg != "" {
				if tasks[i].Attempts < tasks[i].MaxAttempts {
					tasks[i].Status = task.StatusPending
					taskToDispatchID = tasks[i].ID
				} else {
					tasks[i].Status = task.StatusFailed
				}
			} else {
				tasks[i].Status = task.StatusSucceeded
			}

			return tasks, nil
		}

		return nil, fmt.Errorf("handle result task %d: not found", event.TaskID)
	})
	if err != nil {
		return err
	}

	if taskToDispatchID == 0 {
		return nil
	}

	if s.pendingDispatchNotifier != nil {
		s.pendingDispatchNotifier(taskToDispatchID)
		return nil
	}

	_, _, err = s.DispatchPendingTask(taskToDispatchID)
	return err
}

func (s *Service) UpdateTask(id int, title, statusText, command string) (task.Task, error) {
	var updatedTask task.Task
	if err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != id {
				continue
			}

			t := tasks[i]
			task.ApplyRetryDefaults(&t)

			if title != "" {
				t.Title = title
			}

			if statusText != "" {
				if statusText != task.StatusReady {
					return nil, errorf(ErrInvalidArgument, fmt.Sprintf("update task %d: status %q cannot be set manually", id, statusText))
				}

				if task.IsActiveStatus(t.Status) {
					return nil, errorf(ErrConflict, fmt.Sprintf("update task %d: cannot reset active task in status %s", id, t.Status))
				}

				t.Status = task.StatusReady
				t.Attempts = 0
				t.Output = ""
				t.ErrorMsg = ""
			}

			if command != "" {
				if task.IsActiveStatus(t.Status) {
					return nil, errorf(ErrConflict, fmt.Sprintf("update task %d: cannot change command while task is %s", id, t.Status))
				}

				if t.Command != command {
					t.Attempts = 0
					t.Output = ""
					t.ErrorMsg = ""
					if task.IsFinishedStatus(t.Status) {
						t.Status = task.StatusReady
					}
				}

				t.Command = command
			}

			tasks[i] = t
			updatedTask = t
			return tasks, nil
		}

		return nil, errorf(ErrNotFound, fmt.Sprintf("update task %d: not found", id))
	}); err != nil {
		return task.Task{}, err
	}

	return updatedTask, nil
}

func nextID(tasks []task.Task) int {
	maxID := 0
	for _, t := range tasks {
		if t.ID > maxID {
			maxID = t.ID
		}
	}

	return maxID + 1
}
