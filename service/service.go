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

	next := task.Task{
		ID:      nextID(tasks),
		Title:   title,
		Command: command,
		Status:  task.StatusPending,
	}

	tasks = append(tasks, next)

	if err := s.store.Save(tasks); err != nil {
		return task.Task{}, fmt.Errorf("add task %d: %w", next.ID, err)
	}

	return next, nil
}

func (s *Service) ListTasks() ([]task.Task, error) {
	tasks, err := s.store.Load()
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	return tasks, nil
}

func (s *Service) GetID(id int) (task.Task, error) {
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
			t.Status = statusText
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
	tasks, err := s.store.Load()
	if err != nil {
		return task.Task{}, fmt.Errorf("run task %d: %w", id, err)
	}

	for _, t := range tasks {
		if t.ID != id {
			continue
		}

		if t.Command == "" {
			return task.Task{}, fmt.Errorf("run task %d: command is empty", id)
		}

		if err := s.executor.Submit(t); err != nil {
			return task.Task{}, fmt.Errorf("run task %d: %w", id, err)
		}

		return t, nil
	}

	return task.Task{}, fmt.Errorf("run task %d: not found", id)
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
			if tasks[i].ID == event.TaskID {
				tasks[i].Status = task.StatusRunning
				break
			}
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

			tasks[i].Output = event.Output
			tasks[i].ErrorMsg = event.ErrorMsg
			if event.ErrorMsg != "" {
				tasks[i].Status = task.StatusFailed
			} else {
				tasks[i].Status = task.StatusSuccess
			}
			break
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
