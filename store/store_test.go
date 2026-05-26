package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"todo/task"
)

func TestUpdateWritesTasksAtomically(t *testing.T) {
	// 验证更新会先写临时文件再原子替换正式文件，且不会留下临时残留。
	storePath := filepath.Join(t.TempDir(), "tasks.json")
	st := NewFileStore(storePath)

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

	data, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	content := string(data)
	if !strings.Contains(content, `"title": "demo"`) {
		t.Fatalf("store contents = %q, want task payload", content)
	}

	matches, err := filepath.Glob(filepath.Join(filepath.Dir(storePath), filepath.Base(storePath)+".tmp-*"))
	if err != nil {
		t.Fatalf("Glob() error = %v", err)
	}

	if len(matches) != 0 {
		t.Fatalf("temporary files left behind: %v", matches)
	}
}
