package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"todo/task"
)

type Store struct {
	path string
	mu   sync.Mutex
}

func NewFileStore(path string) *Store {
	return &Store{path: path}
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
