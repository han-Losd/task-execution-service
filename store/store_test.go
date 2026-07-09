package store

import (
	"testing"

	"todo/task"
)

func TestMemoryStoreUpdateReplacesTasks(t *testing.T) {
	st := NewMemoryStore()

	if err := st.Update(func([]task.Task) ([]task.Task, error) {
		return []task.Task{{
			ID:      1,
			Title:   "demo",
			Status:  task.StatusQueued,
			Command: "echo ok",
		}}, nil
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	tasks, err := st.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if len(tasks) != 1 || tasks[0].Title != "demo" {
		t.Fatalf("tasks = %#v, want seeded task", tasks)
	}
}
