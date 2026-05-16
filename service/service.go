package service

import (
	"fmt"
	"strings"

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
	title = strings.TrimSpace(title)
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
		Command: strings.TrimSpace(command),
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

	title = strings.TrimSpace(title)
	statusText = strings.TrimSpace(statusText)
	command = strings.TrimSpace(command)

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

		if strings.TrimSpace(t.Command) == "" {
			return task.Task{}, fmt.Errorf("run task %d: command is empty", id)
		}

		if err := s.executor.Submit(t); err != nil {
			return task.Task{}, fmt.Errorf("run task %d: %w", id, err)
		}

		return t, nil
	}

	return task.Task{}, fmt.Errorf("run task %d: not found", id)
}

func (s *Service) HandleStart(start ExecuteStart) error {
	tasks, err := s.store.Load()
	if err != nil {
		return err
	}

	for i := range tasks {
		if tasks[i].ID == start.TaskID {
			tasks[i].Status = task.StatusRunning
			return s.store.Save(tasks)
		}
	}

	return nil
}

func (s *Service) HandleResult(result ExecuteResult) error {
	tasks, err := s.store.Load()
	if err != nil {
		return err
	}

	for i := range tasks {
		if tasks[i].ID == result.TaskID {
			tasks[i].Output = result.Output
			tasks[i].ErrorMsg = result.ErrorMsg
			if result.ErrorMsg != "" {
				tasks[i].Status = task.StatusFailed
			} else {
				tasks[i].Status = task.StatusSuccess
			}
			return s.store.Save(tasks)
		}
	}

	return nil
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
