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

	tasks, err := s.store.Load()
	if err != nil {
		return task.Task{}, fmt.Errorf("add task: %w", err)
	}

	newTask := task.Task{
		ID:      nextID(tasks),
		Title:   title,
		Command: command,
		Status:  task.StatusReady,
	}

	tasks = append(tasks, newTask)

	if err := s.store.Save(tasks); err != nil {
		return task.Task{}, fmt.Errorf("add task %d: %w", newTask.ID, err)
	}

	return newTask, nil
}

func (s *Service) ListTasks() ([]task.Task, error) {
	tasks, err := s.store.Load()
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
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
			return t, nil
		}
	}

	return task.Task{}, fmt.Errorf("get task %d: not found", id)
}

func (s *Service) UpdateTask(id int, title, statusText, command string) (task.Task, error) {
	tasks, err := s.store.Load()
	if err != nil {
		return task.Task{}, fmt.Errorf("update task %d: %w", id, err)
	}

	for i, t := range tasks {
		if t.ID != id {
			continue
		}

		if title != "" {
			t.Title = title
		}

		if statusText != "" {
			if statusText != task.StatusReady {
				return task.Task{}, fmt.Errorf("update task %d: status %q cannot be set manually", id, statusText)
			}

			if t.Status == task.StatusQueued || t.Status == task.StatusRunning {
				return task.Task{}, fmt.Errorf("update task %d: cannot reset active task in status %s", id, t.Status)
			}

			t.Status = task.StatusReady
			t.Output = ""
			t.ErrorMsg = ""
		}

		if command != "" {
			t.Command = command
		}

		tasks[i] = t

		if err := s.store.Save(tasks); err != nil {
			return task.Task{}, fmt.Errorf("update task %d: %w", id, err)
		}

		return t, nil
	}

	return task.Task{}, fmt.Errorf("update task %d: not found", id)
}

func (s *Service) DeleteTask(id int) error {
	tasks, err := s.store.Load()
	if err != nil {
		return fmt.Errorf("delete task %d: %w", id, err)
	}

	for i, t := range tasks {
		if t.ID != id {
			continue
		}

		tasks = append(tasks[:i], tasks[i+1:]...)

		if err := s.store.Save(tasks); err != nil {
			return fmt.Errorf("delete task %d: %w", id, err)
		}

		return nil
	}

	return fmt.Errorf("delete task %d: not found", id)
}

func (s *Service) RunTask(id int) (task.Task, error) {
	taskToDispatch, err := s.markTaskQueued(id)
	if err != nil {
		return task.Task{}, err
	}

	return s.DispatchTask(taskToDispatch)
}

func (s *Service) markTaskQueued(id int) (task.Task, error) {
	var taskToDispatch task.Task

	if err := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != id {
				continue
			}

			if tasks[i].Command == "" {
				return nil, fmt.Errorf("run task %d: command is empty", id)
			}

			switch tasks[i].Status {
			case task.StatusReady:
			case task.StatusQueued:
				return nil, fmt.Errorf("run task %d: already queued", id)
			case task.StatusRunning:
				return nil, fmt.Errorf("run task %d: already running", id)
			case task.StatusSuccess:
				return nil, fmt.Errorf("run task %d: already finished", id)
			case task.StatusFailed:
				return nil, fmt.Errorf("run task %d: failed task cannot rerun yet", id)
			default:
				return nil, fmt.Errorf("run task %d: unknown status %s", id, tasks[i].Status)
			}

			tasks[i].Status = task.StatusQueued
			tasks[i].Output = ""
			tasks[i].ErrorMsg = ""
			taskToDispatch = tasks[i]
			return tasks, nil
		}

		return nil, fmt.Errorf("run task %d: not found", id)
	}); err != nil {
		return task.Task{}, err
	}

	return taskToDispatch, nil
}

func (s *Service) DispatchTask(taskToDispatch task.Task) (task.Task, error) {
	if taskToDispatch.ID == 0 {
		return task.Task{}, fmt.Errorf("dispatch task: empty task")
	}

	if taskToDispatch.Status != task.StatusQueued {
		return task.Task{}, fmt.Errorf("dispatch task %d: status %s cannot dispatch", taskToDispatch.ID, taskToDispatch.Status)
	}

	if err := s.executor.Submit(taskToDispatch); err != nil {
		rollbackErr := s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
			for i := range tasks {
				if tasks[i].ID != taskToDispatch.ID {
					continue
				}

				if tasks[i].Status == task.StatusQueued {
					tasks[i].Status = task.StatusReady
					tasks[i].ErrorMsg = err.Error()
				}

				return tasks, nil
			}

			return tasks, nil
		})
		if rollbackErr != nil {
			return task.Task{}, fmt.Errorf("dispatch task %d: submit failed: %v, rollback failed: %v", taskToDispatch.ID, err, rollbackErr)
		}

		return task.Task{}, fmt.Errorf("dispatch task %d: %w", taskToDispatch.ID, err)
	}

	return taskToDispatch, nil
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
				return tasks, nil
			}

			tasks[i].Status = task.StatusRunning
			return tasks, nil
		}

		return tasks, nil
	})
}

func (s *Service) HandleResult(event Event) error {
	return s.store.Update(func(tasks []task.Task) ([]task.Task, error) {
		for i := range tasks {
			if tasks[i].ID != event.TaskID {
				continue
			}

			if tasks[i].Status != task.StatusRunning {
				return tasks, nil
			}

			tasks[i].Output = event.Output
			tasks[i].ErrorMsg = event.ErrorMsg
			if event.ErrorMsg != "" {
				tasks[i].Status = task.StatusFailed
			} else {
				tasks[i].Status = task.StatusSuccess
			}

			return tasks, nil
		}

		return tasks, nil
	})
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
