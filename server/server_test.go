package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"todo/app"
	"todo/service"
	"todo/store"
	"todo/task"
)

func TestListTasks(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := service.NewTaskService(st, nil)
	seedServerTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusReady,
		Command:     "echo ok",
		MaxAttempts: task.DefaultMaxAttempts,
	}})

	req := httptest.NewRequest(http.MethodGet, "/tasks", nil)
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var tasks []task.Task
	if err := json.NewDecoder(rec.Body).Decode(&tasks); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if len(tasks) != 1 || tasks[0].ID != 1 {
		t.Fatalf("tasks = %#v, want one task", tasks)
	}
}

func TestAddTask(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := service.NewTaskService(st, nil)

	req := httptest.NewRequest(http.MethodPost, "/tasks", bytes.NewBufferString(`{"title":"demo","command":"echo ok"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var current task.Task
	if err := json.NewDecoder(rec.Body).Decode(&current); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if current.Title != "demo" || current.Status != task.StatusReady {
		t.Fatalf("task = %#v, want created ready task", current)
	}
}

func TestGetTaskReturnsNotFound(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := service.NewTaskService(st, nil)

	req := httptest.NewRequest(http.MethodGet, "/tasks/9", nil)
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestRunTaskDispatchesImmediately(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := service.NewExecutor(1, 1, nil)
	executor.Start(nil)
	var eventWG sync.WaitGroup
	eventWG.Add(1)
	go func() {
		defer eventWG.Done()
		for i := 0; i < 2; i++ {
			<-executor.Events()
		}
	}()
	defer func() {
		executor.Stop()
		eventWG.Wait()
	}()

	svc := service.NewTaskService(st, executor)
	seedServerTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusReady,
		Command:     "echo ok",
		MaxAttempts: task.DefaultMaxAttempts,
	}})

	req := httptest.NewRequest(http.MethodPost, "/tasks/1/run", nil)
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var current task.Task
	if err := json.NewDecoder(rec.Body).Decode(&current); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if current.Status != task.StatusQueued {
		t.Fatalf("status = %s, want %s", current.Status, task.StatusQueued)
	}
}

func TestRunTaskReturnsConflictForTerminalTask(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := service.NewTaskService(st, nil)
	seedServerTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusFailed,
		Command:     "echo ok",
		Attempts:    3,
		MaxAttempts: task.DefaultMaxAttempts,
	}})

	req := httptest.NewRequest(http.MethodPost, "/tasks/1/run", nil)
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
}

func TestDeleteTaskReturnsNoContent(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := service.NewTaskService(st, nil)
	seedServerTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusReady,
		Command:     "echo ok",
		MaxAttempts: task.DefaultMaxAttempts,
	}})

	req := httptest.NewRequest(http.MethodDelete, "/tasks/1", nil)
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func seedServerTasks(t *testing.T, st *store.Store, seeded []task.Task) {
	t.Helper()

	if err := st.Update(func([]task.Task) ([]task.Task, error) {
		cloned := make([]task.Task, len(seeded))
		copy(cloned, seeded)
		return cloned, nil
	}); err != nil {
		t.Fatalf("seed tasks: %v", err)
	}
}
