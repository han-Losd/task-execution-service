package service

import (
	"fmt"

	"todo/store"
	"todo/task"
)

type Service struct {
	store    *store.Store
	executor *Executor
}

const recoveredRunningMsg = "recovered from interrupted execution"

func NewTaskService(st *store.Store, executor *Executor) *Service {
	return &Service{
		store:    st,
		executor: executor,
	}
}

func (s *Service) AddTask(title, command string) (task.Task, error) {
	if title == "" {
		return task.Task{}, fmt.Errorf("add task: title is required")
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

	return task.Task{}, fmt.Errorf("get task %d: not found", id)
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
				return nil, fmt.Errorf("delete task %d: cannot delete active task in status %s", id, t.Status)
			}

			return append(tasks[:i], tasks[i+1:]...), nil
		}

		return nil, fmt.Errorf("delete task %d: not found", id)
	}); err != nil {
		return err
	}

	return nil
}

func (s *Service) RecoverTasks() error {
	return s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			task.ApplyRetryDefaults(&tasks[i])

			if tasks[i].Status != task.StatusRunning {
				continue
			}

			tasks[i].Status = task.StatusQueued
			if tasks[i].ErrorMsg == "" {
				tasks[i].ErrorMsg = recoveredRunningMsg
			} else {
				tasks[i].ErrorMsg = fmt.Sprintf("%s; %s", tasks[i].ErrorMsg, recoveredRunningMsg)
			}
		}

		return tasks, nil
	})
}

func (s *Service) ResumeQueuedTasks() error {
	tasks, err := s.store.Load()
	if err != nil {
		return fmt.Errorf("resume queued tasks: %w", err)
	}

	for _, current := range tasks {
		task.ApplyRetryDefaults(&current)
		if current.Status != task.StatusQueued {
			continue
		}

		if err := s.submitTask(current); err != nil {
			updateErr := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
				for i := range tasks {
					if tasks[i].ID != current.ID {
						continue
					}

					if tasks[i].Status != task.StatusQueued {
						return nil, fmt.Errorf("resume queued task %d: found status %s", current.ID, tasks[i].Status)
					}

					if tasks[i].ErrorMsg == "" {
						tasks[i].ErrorMsg = err.Error()
					} else {
						tasks[i].ErrorMsg = fmt.Sprintf("%s; resume dispatch failed: %v", tasks[i].ErrorMsg, err)
					}
					return tasks, nil
				}

				return nil, fmt.Errorf("resume queued task %d: not found", current.ID)
			})
			if updateErr != nil {
				return fmt.Errorf("resume queued task %d: submit failed: %v, update failed: %v", current.ID, err, updateErr)
			}

			return fmt.Errorf("resume queued task %d: %w", current.ID, err)
		}
	}

	return nil
}

func (s *Service) RunTask(id int) (task.Task, error) {
	queuedTask, _, err := s.prepareTaskDispatch("run", id, s.checkRunTask(id))
	if err != nil {
		return task.Task{}, err
	}

	return queuedTask, nil
}

func (s *Service) prepareTaskDispatch(action string, id int, validate func(*task.Task) error) (task.Task, task.Task, error) {
	var taskToDispatch task.Task
	var rollbackTask task.Task

	if err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != id {
				continue
			}

			if tasks[i].Command == "" {
				return nil, fmt.Errorf("%s task %d: command is empty", action, id)
			}

			task.ApplyRetryDefaults(&tasks[i])
			rollbackTask = tasks[i]

			if err := validate(&tasks[i]); err != nil {
				return nil, err
			}

			tasks[i].Status = task.StatusQueued
			tasks[i].Output = ""
			tasks[i].ErrorMsg = ""
			taskToDispatch = tasks[i]
			return tasks, nil
		}

		return nil, fmt.Errorf("%s task %d: not found", action, id)
	}); err != nil {
		return task.Task{}, task.Task{}, err
	}

	return taskToDispatch, rollbackTask, nil
}

func (s *Service) checkRunTask(id int) func(*task.Task) error {
	return func(t *task.Task) error {
		switch t.Status {
		case task.StatusReady:
			t.Attempts = 0
			return nil
		case task.StatusQueued:
			return fmt.Errorf("run task %d: already queued", id)
		case task.StatusRunning:
			return fmt.Errorf("run task %d: already running", id)
		case task.StatusSuccess:
			return fmt.Errorf("run task %d: already finished", id)
		case task.StatusFailed:
			return fmt.Errorf("run task %d: failed task is terminal, reset it to ready before rerun", id)
		default:
			return fmt.Errorf("run task %d: unknown status %s", id, t.Status)
		}
	}
}

func (s *Service) dispatchTask(taskToDispatch task.Task, rollbackTask task.Task) (task.Task, error) {
	if taskToDispatch.ID == 0 {
		return task.Task{}, fmt.Errorf("dispatch task: empty task")
	}

	if taskToDispatch.Status != task.StatusQueued {
		return task.Task{}, fmt.Errorf("dispatch task %d: status %s cannot dispatch", taskToDispatch.ID, taskToDispatch.Status)
	}

	if err := s.submitTask(taskToDispatch); err != nil {
		rollbackErr := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
			for i := range tasks {
				if tasks[i].ID != taskToDispatch.ID {
					continue
				}

				if tasks[i].Status != task.StatusQueued {
					return nil, fmt.Errorf("dispatch task %d: cannot rollback task in status %s", taskToDispatch.ID, tasks[i].Status)
				}

				tasks[i] = rollbackTask
				if tasks[i].ErrorMsg == "" {
					tasks[i].ErrorMsg = err.Error()
				} else {
					tasks[i].ErrorMsg = fmt.Sprintf("%s; dispatch failed: %v", tasks[i].ErrorMsg, err)
				}
				return tasks, nil
			}

			return nil, fmt.Errorf("dispatch task %d: rollback target not found", taskToDispatch.ID)
		})
		if rollbackErr != nil {
			return task.Task{}, fmt.Errorf("dispatch task %d: submit failed: %v, rollback failed: %v", taskToDispatch.ID, err, rollbackErr)
		}

		return task.Task{}, fmt.Errorf("dispatch task %d: %w", taskToDispatch.ID, err)
	}

	return taskToDispatch, nil
}

func (s *Service) submitTask(taskToDispatch task.Task) error {
	if s.executor == nil {
		return fmt.Errorf("executor not configured")
	}

	return s.executor.Submit(taskToDispatch)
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
	var taskToDispatch task.Task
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
					tasks[i].Status = task.StatusQueued
					taskToDispatch = tasks[i]
				} else {
					tasks[i].Status = task.StatusFailed
				}
			} else {
				tasks[i].Status = task.StatusSuccess
			}

			return tasks, nil
		}

		return nil, fmt.Errorf("handle result task %d: not found", event.TaskID)
	})
	if err != nil {
		return err
	}

	if taskToDispatch.ID == 0 {
		return nil
	}

	if err := s.submitTask(taskToDispatch); err != nil {
		return s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
			for i := range tasks {
				if tasks[i].ID != taskToDispatch.ID {
					continue
				}

				if tasks[i].Status != task.StatusQueued {
					return nil, fmt.Errorf("handle result task %d: requeue dispatch found status %s", taskToDispatch.ID, tasks[i].Status)
				}

				if tasks[i].ErrorMsg == "" {
					tasks[i].ErrorMsg = err.Error()
				} else {
					tasks[i].ErrorMsg = fmt.Sprintf("%s; requeue dispatch failed: %v", tasks[i].ErrorMsg, err)
				}
				return tasks, nil
			}

			return nil, fmt.Errorf("handle result task %d: requeue dispatch target not found", taskToDispatch.ID)
		})
	}

	return nil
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
					return nil, fmt.Errorf("update task %d: status %q cannot be set manually", id, statusText)
				}

				if task.IsActiveStatus(t.Status) {
					return nil, fmt.Errorf("update task %d: cannot reset active task in status %s", id, t.Status)
				}

				t.Status = task.StatusReady
				t.Attempts = 0
				t.Output = ""
				t.ErrorMsg = ""
			}

			if command != "" {
				if task.IsActiveStatus(t.Status) {
					return nil, fmt.Errorf("update task %d: cannot change command while task is %s", id, t.Status)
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

		return nil, fmt.Errorf("update task %d: not found", id)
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
