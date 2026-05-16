package service

import (
	"fmt"
	"strings"
	"time"

	"todo/store"
	"todo/task"
)

type Service struct {
	store *store.Store
}

func New(st *store.Store) *Service {
	return &Service{store: st}
}

func (s *Service) Add(title string) (task.Task, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return task.Task{}, fmt.Errorf("add task: title is required")
	}

	tasks, err := s.store.Read()
	if err != nil {
		return task.Task{}, fmt.Errorf("add task: %w", err)
	}

	now := time.Now()
	next := task.Task{
		ID:        newID(now),
		Title:     title,
		Status:    task.StatusNew,
		CreatedAt: now,
		UpdatedAt: now,
	}

	tasks = append(tasks, next)

	if err := s.store.Update(tasks); err != nil {
		return task.Task{}, fmt.Errorf("add task %s: %w", next.ID, err)
	}

	return next, nil
}

func (s *Service) List() ([]task.Task, error) {
	tasks, err := s.store.Read()
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	return tasks, nil
}

func (s *Service) Get(id string) (task.Task, error) {
	tasks, err := s.store.Read()
	if err != nil {
		return task.Task{}, fmt.Errorf("get task %s: %w", id, err)
	}

	for _, t := range tasks {
		if t.ID == id {
			return t, nil
		}
	}

	return task.Task{}, fmt.Errorf("get task %s: not found", id)
}

func (s *Service) Update(id, title, statusText string) (task.Task, error) {
	tasks, err := s.store.Read()
	if err != nil {
		return task.Task{}, fmt.Errorf("update task %s: %w", id, err)
	}

	title = strings.TrimSpace(title)
	statusText = strings.TrimSpace(statusText)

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

		t.UpdatedAt = time.Now()
		tasks[i] = t

		if err := s.store.Update(tasks); err != nil {
			return task.Task{}, fmt.Errorf("update task %s: %w", id, err)
		}

		return t, nil
	}

	return task.Task{}, fmt.Errorf("update task %s: not found", id)
}

func (s *Service) Delete(id string) error {
	tasks, err := s.store.Read()
	if err != nil {
		return fmt.Errorf("delete task %s: %w", id, err)
	}

	for i, t := range tasks {
		if t.ID != id {
			continue
		}

		tasks = append(tasks[:i], tasks[i+1:]...)

		if err := s.store.Update(tasks); err != nil {
			return fmt.Errorf("delete task %s: %w", id, err)
		}

		return nil
	}

	return fmt.Errorf("delete task %s: not found", id)
}

func newID(now time.Time) string {
	return fmt.Sprintf("task-%d", now.UnixNano())
}
