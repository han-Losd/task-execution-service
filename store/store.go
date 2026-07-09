package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"todo/task"
)

type Store struct {
	path string
	mu   sync.Mutex
}

type PendingPatch struct {
	ClearOutput   bool
	ClearError    bool
	ResetAttempts bool
	ErrorMsg      string
	AppendError   bool
}

func NewFileStore(path string) *Store {
	return &Store{path: path}
}

func (s *Store) Create(newTask task.Task) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return task.Task{}, err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return task.Task{}, err
	}

	now := time.Now().UTC()
	newTask.ID = nextID(tasks)
	if newTask.CreatedAt.IsZero() {
		newTask.CreatedAt = now
	}
	newTask.UpdatedAt = now
	tasks = append(tasks, newTask)

	if err := s.writeUnlocked(tasks); err != nil {
		return task.Task{}, err
	}

	return newTask, nil
}

func (s *Store) List() ([]task.Task, error) {
	return s.Load()
}

func (s *Store) GetByID(id int) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return task.Task{}, err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return task.Task{}, err
	}

	for _, current := range tasks {
		if current.ID == id {
			return current, nil
		}
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) UpdateTask(updated task.Task) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return task.Task{}, err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return task.Task{}, err
	}

	for i := range tasks {
		if tasks[i].ID != updated.ID {
			continue
		}

		if updated.CreatedAt.IsZero() {
			updated.CreatedAt = tasks[i].CreatedAt
		}
		updated.UpdatedAt = time.Now().UTC()
		tasks[i] = updated
		if err := s.writeUnlocked(tasks); err != nil {
			return task.Task{}, err
		}

		return updated, nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) Delete(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return err
	}

	for i := range tasks {
		if tasks[i].ID != id {
			continue
		}

		tasks = append(tasks[:i], tasks[i+1:]...)
		return s.writeUnlocked(tasks)
	}

	return ErrTaskNotFound
}

func (s *Store) ListPending() ([]task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return nil, err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return nil, err
	}

	pending := make([]task.Task, 0)
	for _, current := range tasks {
		if current.Status == task.StatusPending {
			pending = append(pending, current)
		}
	}

	return pending, nil
}

func (s *Store) RecoverInterruptedTasks() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return err
	}

	for i := range tasks {
		task.ApplyRetryDefaults(&tasks[i])

		if tasks[i].Status != task.StatusQueued && tasks[i].Status != task.StatusRunning {
			continue
		}

		tasks[i].Status = task.StatusPending
		tasks[i].UpdatedAt = time.Now().UTC()
		if tasks[i].ErrorMsg == "" {
			tasks[i].ErrorMsg = "recovered from interrupted execution"
		} else {
			tasks[i].ErrorMsg = fmt.Sprintf("%s; %s", tasks[i].ErrorMsg, "recovered from interrupted execution")
		}
	}

	return s.writeUnlocked(tasks)
}

func (s *Store) MarkPending(id int, fromStatus string, patch PendingPatch) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return task.Task{}, err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return task.Task{}, err
	}

	for i := range tasks {
		if tasks[i].ID != id {
			continue
		}

		if tasks[i].Status != fromStatus {
			return task.Task{}, ErrStatusConflict
		}

		tasks[i].Status = task.StatusPending
		tasks[i].UpdatedAt = time.Now().UTC()
		if patch.ResetAttempts {
			tasks[i].Attempts = 0
		}
		if patch.ClearOutput {
			tasks[i].Output = ""
		}
		if patch.ClearError {
			tasks[i].ErrorMsg = ""
		}
		if patch.ErrorMsg != "" {
			if patch.AppendError && tasks[i].ErrorMsg != "" {
				tasks[i].ErrorMsg = fmt.Sprintf("%s; %s", tasks[i].ErrorMsg, patch.ErrorMsg)
			} else {
				tasks[i].ErrorMsg = patch.ErrorMsg
			}
		}

		if err := s.writeUnlocked(tasks); err != nil {
			return task.Task{}, err
		}

		return tasks[i], nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) MarkQueued(id int) (task.Task, error) {
	return s.updateStatus(id, task.StatusPending, task.StatusQueued)
}

func (s *Store) MarkRunning(id int) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return task.Task{}, err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return task.Task{}, err
	}

	for i := range tasks {
		if tasks[i].ID != id {
			continue
		}

		if tasks[i].Status != task.StatusQueued {
			return task.Task{}, ErrStatusConflict
		}

		task.ApplyRetryDefaults(&tasks[i])
		tasks[i].Status = task.StatusRunning
		tasks[i].Attempts++
		tasks[i].UpdatedAt = time.Now().UTC()

		if err := s.writeUnlocked(tasks); err != nil {
			return task.Task{}, err
		}

		return tasks[i], nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) MarkFailed(id int, fromStatus, reason string) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return task.Task{}, err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return task.Task{}, err
	}

	for i := range tasks {
		if tasks[i].ID != id {
			continue
		}

		if tasks[i].Status != fromStatus {
			return task.Task{}, ErrStatusConflict
		}

		tasks[i].Status = task.StatusFailed
		tasks[i].UpdatedAt = time.Now().UTC()
		if reason != "" {
			if tasks[i].ErrorMsg == "" {
				tasks[i].ErrorMsg = reason
			} else {
				tasks[i].ErrorMsg = fmt.Sprintf("%s; %s", tasks[i].ErrorMsg, reason)
			}
		}

		if err := s.writeUnlocked(tasks); err != nil {
			return task.Task{}, err
		}

		return tasks[i], nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) CompleteTask(id int, nextStatus, output, errorMsg, resultPath string, finishedAt *time.Time) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return task.Task{}, err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return task.Task{}, err
	}

	for i := range tasks {
		if tasks[i].ID != id {
			continue
		}

		if tasks[i].Status != task.StatusRunning {
			return task.Task{}, ErrStatusConflict
		}

		tasks[i].Status = nextStatus
		tasks[i].Output = output
		tasks[i].ErrorMsg = errorMsg
		tasks[i].ResultPath = resultPath
		tasks[i].FinishedAt = finishedAt
		tasks[i].UpdatedAt = time.Now().UTC()

		if err := s.writeUnlocked(tasks); err != nil {
			return task.Task{}, err
		}

		return tasks[i], nil
	}

	return task.Task{}, ErrTaskNotFound
}

func (s *Store) Load() ([]task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return nil, err
	}

	return s.loadUnlocked()
}

func (s *Store) Update(fn func([]task.Task) ([]task.Task, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return err
	}

	tasks, err = fn(tasks)
	if err != nil {
		return err
	}

	return s.writeUnlocked(tasks)
}

func (s *Store) loadUnlocked() ([]task.Task, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil, err
	}

	var tasks []task.Task
	if len(data) != 0 {
		if err := json.Unmarshal(data, &tasks); err != nil {
			return nil, err
		}
	}

	return tasks, nil
}

func (s *Store) writeUnlocked(tasks []task.Task) error {
	data, err := json.MarshalIndent(tasks, "", "  ")
	if err != nil {
		return err
	}

	dir := filepath.Dir(s.path)
	tempFile, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return err
	}

	tempPath := tempFile.Name()
	cleanup := func() {
		_ = os.Remove(tempPath)
	}

	if _, err := tempFile.Write(data); err != nil {
		_ = tempFile.Close()
		cleanup()
		return err
	}

	if err := tempFile.Sync(); err != nil {
		_ = tempFile.Close()
		cleanup()
		return err
	}

	if err := tempFile.Close(); err != nil {
		cleanup()
		return err
	}

	if err := os.Rename(tempPath, s.path); err != nil {
		cleanup()
		return err
	}

	if dirHandle, err := os.Open(dir); err == nil {
		if syncErr := dirHandle.Sync(); syncErr != nil {
			_ = dirHandle.Close()
			return fmt.Errorf("sync store dir: %w", syncErr)
		}
		_ = dirHandle.Close()
	}

	return nil
}

func (s *Store) ensure() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	if _, err := os.Stat(s.path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := os.WriteFile(s.path, []byte("[]"), 0644); err != nil {
		return err
	}

	return nil
}

func (s *Store) updateStatus(id int, fromStatus, toStatus string) (task.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return task.Task{}, err
	}

	tasks, err := s.loadUnlocked()
	if err != nil {
		return task.Task{}, err
	}

	for i := range tasks {
		if tasks[i].ID != id {
			continue
		}

		if tasks[i].Status != fromStatus {
			return task.Task{}, ErrStatusConflict
		}

		tasks[i].Status = toStatus
		tasks[i].UpdatedAt = time.Now().UTC()
		if err := s.writeUnlocked(tasks); err != nil {
			return task.Task{}, err
		}

		return tasks[i], nil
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
