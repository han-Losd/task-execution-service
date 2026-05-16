```go
package service

import (
	"errors"
	"time"

	"todo/model"
	"todo/store"
)

type TaskService struct {
	store    store.TaskStore
	executor *Executor
}

func NewTaskService(s store.TaskStore, executor *Executor) *TaskService {
	return &TaskService{
		store:    s,
		executor: executor,
	}
}

func (s *TaskService) ListTasks() ([]model.Task, error) {
	return s.store.Load()
}

func (s *TaskService) AddTask(title string, command string) error {
	if title == "" {
		return errors.New("title can not be empty")
	}
	if command == "" {
		return errors.New("command cannot be empty")
	}

	tasks, err := s.store.Load()
	if err != nil {
		return err
	}

	now := time.Now()

	newTask := model.Task{
		ID:        nextID(tasks),
		Title:     title,
		Status:    model.StatusPending,
		Command:   command,
		CreatedAt: now,
		UpdatedAt: now,
	}
	tasks = append(tasks, newTask)
	return s.store.Save(tasks)
}

func (s *TaskService) ExecuteTask(id int) error {
	tasks, err := s.store.Load()
	if err != nil {
		return err
	}
	index := -1
	for i := range tasks {
		if tasks[i].ID == id {
			index = i
			break
		}
	}
	if index == -1 {
		return errors.New("task not found")
	}
	task := &tasks[index]
	if task.Command == "" {
		return errors.New("command is empty")
	}
	oldStatus := tasks[index].Status

	tasks[index].Status = model.StatusRunning
	tasks[index].StartedAt = time.Now()
	tasks[index].UpdatedAt = time.Now()

	if err := s.store.Save(tasks); err != nil {
		return err
	}

	if err := s.executor.Submit(tasks[index]); err != nil {
		tasks[index].Status = oldStatus
		tasks[index].StartedAt = time.Time{}
		tasks[index].UpdatedAt = time.Now()
		_ = s.store.Save(tasks)
		return err
	}
	return nil
}

func (s *TaskService) HandleResult(r ExecuteResult) error {
	tasks, err := s.store.Load()
	if err != nil {
		return err
	}

	for i := range tasks {
		if tasks[i].ID == r.TaskID {
			if r.Err != nil {
				tasks[i].Status = model.StatusFailed
				tasks[i].ErrorMsg = r.Err.Error()
			} else {
				tasks[i].Status = model.StatusSuccess
				tasks[i].Output = r.Output
			}
			tasks[i].FinishedAt = r.FinishedAt
			tasks[i].UpdatedAt = time.Now()
			break
		}
	}

	return s.store.Save(tasks)
}

func (s *TaskService) CompleteTask(id int) error {
	tasks, err := s.store.Load()
	if err != nil {
		return err
	}
	found := false
	for i := range tasks {
		if tasks[i].ID == id {
			tasks[i].Status = model.StatusSuccess
			found = true
			break
		}
	}
	if !found {
		return errors.New("task not found")
	}
	return s.store.Save(tasks)
}

func (s *TaskService) DeleteTask(id int) error {
	tasks, err := s.store.Load()
	if err != nil {
		return err
	}

	index := -1
	for i := range tasks {
		if tasks[i].ID == id {
			index = i
			break
		}
	}

	if index == -1 {
		return errors.New("task not found")
	}

	tasks = append(tasks[:index], tasks[index+1:]...)

	return s.store.Save(tasks)
}

func nextID(tasks []model.Task) int {
	maxID := 0
	for _, task := range tasks {
		if task.ID > maxID {
			maxID = task.ID
		}
	}
	return maxID + 1
}

```

