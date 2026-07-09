package store

import (
	"fmt"
	"sync"
	"time"

	"todo/task"
)

type Store struct {
	mu    sync.Mutex
	tasks []task.Task
}

type PendingPatch struct {
	ClearOutput   bool
	ClearError    bool
	ResetAttempts bool
	ErrorMsg      string
	AppendError   bool
}

func NewMemoryStore() *Store {
	return &Store{}
}

func (s *Store) Create(newTask task.Task) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	newTask.ID = nextID(s.tasks)
	if newTask.CreatedAt.IsZero() {
		newTask.CreatedAt = now
	}
	newTask.UpdatedAt = now
	s.tasks = append(s.tasks, newTask)
	return newTask, nil
}

func (s *Store) List() ([]task.Task, error) {
	return s.Load()
}

func (s *Store) GetByID(id int) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, current := range s.tasks {
		if current.ID == id {
			return current, nil
		}
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) UpdateTask(updated task.Task) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.tasks {
		if s.tasks[i].ID != updated.ID {
			continue
		}

		if updated.CreatedAt.IsZero() {
			updated.CreatedAt = s.tasks[i].CreatedAt
		}
		updated.UpdatedAt = time.Now().UTC()
		s.tasks[i] = updated
		return updated, nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) Delete(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.tasks {
		if s.tasks[i].ID != id {
			continue
		}

		s.tasks = append(s.tasks[:i], s.tasks[i+1:]...)
		return nil
	}

	return ErrTaskNotFound
}

func (s *Store) ListPending() ([]task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pending := make([]task.Task, 0)
	for _, current := range s.tasks {
		if current.Status == task.StatusPending {
			pending = append(pending, current)
		}
	}

	return pending, nil
}

func (s *Store) RecoverInterruptedTasks() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.tasks {
		task.ApplyRetryDefaults(&s.tasks[i])

		if s.tasks[i].Status != task.StatusQueued && s.tasks[i].Status != task.StatusRunning {
			continue
		}

		s.tasks[i].Status = task.StatusPending
		s.tasks[i].UpdatedAt = time.Now().UTC()
		if s.tasks[i].ErrorMsg == "" {
			s.tasks[i].ErrorMsg = "recovered from interrupted execution"
		} else {
			s.tasks[i].ErrorMsg = fmt.Sprintf("%s; %s", s.tasks[i].ErrorMsg, "recovered from interrupted execution")
		}
	}

	return nil
}

func (s *Store) MarkPending(id int, fromStatus string, patch PendingPatch) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.tasks {
		if s.tasks[i].ID != id {
			continue
		}

		if s.tasks[i].Status != fromStatus {
			return task.Task{}, ErrStatusConflict
		}

		s.tasks[i].Status = task.StatusPending
		s.tasks[i].UpdatedAt = time.Now().UTC()
		if patch.ResetAttempts {
			s.tasks[i].Attempts = 0
		}
		if patch.ClearOutput {
			s.tasks[i].Output = ""
		}
		if patch.ClearError {
			s.tasks[i].ErrorMsg = ""
		}
		if patch.ErrorMsg != "" {
			if patch.AppendError && s.tasks[i].ErrorMsg != "" {
				s.tasks[i].ErrorMsg = fmt.Sprintf("%s; %s", s.tasks[i].ErrorMsg, patch.ErrorMsg)
			} else {
				s.tasks[i].ErrorMsg = patch.ErrorMsg
			}
		}

		return s.tasks[i], nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) MarkQueued(id int) (task.Task, error) {
	return s.updateStatus(id, task.StatusPending, task.StatusQueued)
}

func (s *Store) MarkRunning(id int) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.tasks {
		if s.tasks[i].ID != id {
			continue
		}

		if s.tasks[i].Status != task.StatusQueued {
			return task.Task{}, ErrStatusConflict
		}

		task.ApplyRetryDefaults(&s.tasks[i])
		s.tasks[i].Status = task.StatusRunning
		s.tasks[i].Attempts++
		s.tasks[i].UpdatedAt = time.Now().UTC()
		return s.tasks[i], nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) MarkFailed(id int, fromStatus, reason string) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.tasks {
		if s.tasks[i].ID != id {
			continue
		}

		if s.tasks[i].Status != fromStatus {
			return task.Task{}, ErrStatusConflict
		}

		s.tasks[i].Status = task.StatusFailed
		s.tasks[i].UpdatedAt = time.Now().UTC()
		if reason != "" {
			if s.tasks[i].ErrorMsg == "" {
				s.tasks[i].ErrorMsg = reason
			} else {
				s.tasks[i].ErrorMsg = fmt.Sprintf("%s; %s", s.tasks[i].ErrorMsg, reason)
			}
		}

		return s.tasks[i], nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) CompleteTask(id int, nextStatus, output, errorMsg, resultPath string, finishedAt *time.Time) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.tasks {
		if s.tasks[i].ID != id {
			continue
		}

		if s.tasks[i].Status != task.StatusRunning {
			return task.Task{}, ErrStatusConflict
		}

		s.tasks[i].Status = nextStatus
		s.tasks[i].Output = output
		s.tasks[i].ErrorMsg = errorMsg
		s.tasks[i].ResultPath = resultPath
		s.tasks[i].FinishedAt = finishedAt
		s.tasks[i].UpdatedAt = time.Now().UTC()
		return s.tasks[i], nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) Load() ([]task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tasks := make([]task.Task, len(s.tasks))
	copy(tasks, s.tasks)
	return tasks, nil
}

func (s *Store) Update(fn func([]task.Task) ([]task.Task, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current := make([]task.Task, len(s.tasks))
	copy(current, s.tasks)

	updated, err := fn(current)
	if err != nil {
		return err
	}

	s.tasks = updated
	return nil
}

func (s *Store) updateStatus(id int, fromStatus, toStatus string) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.tasks {
		if s.tasks[i].ID != id {
			continue
		}

		if s.tasks[i].Status != fromStatus {
			return task.Task{}, ErrStatusConflict
		}

		s.tasks[i].Status = toStatus
		s.tasks[i].UpdatedAt = time.Now().UTC()
		return s.tasks[i], nil
	}

	return task.Task{}, ErrTaskNotFound
}

func nextID(tasks []task.Task) int {
	maxID := 0
	for _, current := range tasks {
		if current.ID > maxID {
			maxID = current.ID
		}
	}

	return maxID + 1
}
