package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"todo/app"
	"todo/service"
	"todo/store"
	"todo/task"
)

func TestListTasks(t *testing.T) {
	// 验证列表接口会返回已有任务，并给出 200 状态码。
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

func TestHealthz(t *testing.T) {
	// 验证健康检查接口会返回 ok 状态。
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	New(nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if body["status"] != "ok" {
		t.Fatalf("body = %#v, want status ok", body)
	}

	if rec.Header().Get("X-Request-Id") == "" {
		t.Fatal("missing X-Request-Id header")
	}
	if rec.Header().Get("X-Trace-Id") == "" {
		t.Fatal("missing X-Trace-Id header")
	}
}

func TestAddTask(t *testing.T) {
	// 验证新增任务接口会创建 ready 状态的任务并返回 201。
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
	// 验证请求不存在的任务时，服务端会返回 404。
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := service.NewTaskService(st, nil)

	req := httptest.NewRequest(http.MethodGet, "/tasks/9", nil)
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestSubmitTaskDispatchesImmediately(t *testing.T) {
	// 验证提交执行请求接口会返回“已接受”的 pending 状态。
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := service.NewTaskService(st, nil)
	seedServerTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusReady,
		Command:     "echo ok",
		MaxAttempts: task.DefaultMaxAttempts,
	}})

	req := httptest.NewRequest(http.MethodPost, "/tasks/1/submit", nil)
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var current task.Task
	if err := json.NewDecoder(rec.Body).Decode(&current); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if current.Status != task.StatusPending {
		t.Fatalf("status = %s, want %s", current.Status, task.StatusPending)
	}
}

func TestSubmitTaskReturnsConflictForTerminalTask(t *testing.T) {
	// 验证终态任务再次提交执行请求时，服务端会返回冲突状态。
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

	req := httptest.NewRequest(http.MethodPost, "/tasks/1/submit", nil)
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
}

func TestSubmitTaskReturnsServiceUnavailableWhenExecutorCannotAcceptWork(t *testing.T) {
	// 挂了 runtime dispatcher 的服务在 executor 不可用时应返回 503，
	// 而不是把任务推进到 pending。
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	executor := service.NewExecutor(1, 1, nil)
	svc := service.NewTaskService(st, executor)
	svc.SetPendingDispatchNotifier(func(int) {})
	seedServerTasks(t, st, []task.Task{{
		ID:          1,
		Title:       "demo",
		Status:      task.StatusReady,
		Command:     "echo ok",
		MaxAttempts: task.DefaultMaxAttempts,
	}})

	req := httptest.NewRequest(http.MethodPost, "/tasks/1/submit", nil)
	rec := httptest.NewRecorder()

	New(app.New(svc)).ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d body=%s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
}

func TestDeleteTaskReturnsNoContent(t *testing.T) {
	// 验证删除任务成功时，服务端会返回 204 无内容。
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

func TestMetricsEndpointIncludesHTTPSeries(t *testing.T) {
	st := store.NewFileStore(t.TempDir() + "/tasks.json")
	svc := service.NewTaskService(st, nil)
	handler := New(app.New(svc))

	firstReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	firstRec := httptest.NewRecorder()
	handler.ServeHTTP(firstRec, firstReq)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	body := rec.Body.String()
	if !strings.Contains(body, "todo_http_requests_total") {
		t.Fatalf("metrics body = %q, want todo_http_requests_total", body)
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
