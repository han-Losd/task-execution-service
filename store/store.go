package store

import (
	"encoding/json"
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

	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil, err
	}

	if len(data) == 0 {
		return []task.Task{}, nil
	}

	var tasks []task.Task
	if err := json.Unmarshal(data, &tasks); err != nil {
		return nil, err
	}

	return tasks, nil
}

func (s *Store) Save(tasks []task.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return err
	}

	data, err := json.MarshalIndent(tasks, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(s.path, data, 0644)
}

func (s *Store) Update(fn func([]task.Task) ([]task.Task, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensure(); err != nil {
		return err
	}

	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}

	var tasks []task.Task
	if len(data) != 0 {
		if err := json.Unmarshal(data, &tasks); err != nil {
			return err
		}
	}

	tasks, err = fn(tasks)
	if err != nil {
		return err
	}

	data, err = json.MarshalIndent(tasks, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(s.path, data, 0644)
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
