package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"todo/app"
	"todo/client"
	"todo/runner"
	todoruntime "todo/runtime"
	"todo/server"
	"todo/service"
	"todo/store"
	"todo/task"
)

type testRuntime struct {
	store   *store.Store
	service *service.Service
	exec    *service.Executor
	client  *client.Client

	cancel   context.CancelFunc
	eventWG  sync.WaitGroup
	eventErr chan error
}

func newTestRuntime(t *testing.T) *testRuntime {
	t.Helper()

	storePath := filepath.Join(t.TempDir(), "tasks.json")
	st := store.NewFileStore(storePath)
	exec := service.NewExecutor(1, 10, runner.NewShellRunner())
	exec.SetTaskTimeout(2 * time.Second)
	svc := service.NewTaskService(st, exec)
	pendingCoordinator := todoruntime.NewPendingCoordinator(svc, todoruntime.Config{
		QueueSize:                   10,
		PendingDispatchPollInterval: 25 * time.Millisecond,
		PendingDispatchTimeout:      2 * time.Second,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.SetPendingDispatchNotifier(pendingCoordinator.Enqueue)
	handler := server.New(app.New(svc))
	httpClient := &http.Client{
		Transport: handlerRoundTripper{handler: handler},
	}

	ctx, cancel := context.WithCancel(context.Background())
	exec.Start(ctx)
	go pendingCoordinator.Run(ctx)

	rt := &testRuntime{
		store:    st,
		service:  svc,
		exec:     exec,
		client:   client.NewWithHTTPClient("http://todo.test", httpClient),
		cancel:   cancel,
		eventErr: make(chan error, 1),
	}

	rt.eventWG.Add(1)
	go func() {
		defer rt.eventWG.Done()
		for event := range exec.Events() {
			if err := svc.HandleEvent(event); err != nil {
				select {
				case rt.eventErr <- err:
				default:
				}
			}
		}
	}()

	t.Cleanup(func() {
		rt.close()
	})

	return rt
}

func (rt *testRuntime) close() {
	rt.cancel()
	rt.exec.Stop()
	rt.eventWG.Wait()
}

func (rt *testRuntime) assertNoEventErrors(t *testing.T) {
	t.Helper()

	select {
	case err := <-rt.eventErr:
		t.Fatalf("event handling error: %v", err)
	default:
	}
}

func waitForTaskStatus(t *testing.T, apiClient *client.Client, id int, want string) task.Task {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	var last task.Task

	for time.Now().Before(deadline) {
		current, err := apiClient.GetTask(id)
		if err == nil {
			last = current
			if current.Status == want {
				return current
			}
		}

		time.Sleep(25 * time.Millisecond)
	}

	t.Fatalf("task %d did not reach status %s, last task = %#v", id, want, last)
	return task.Task{}
}

type handlerRoundTripper struct {
	handler http.Handler
}

func (rt handlerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rt.handler.ServeHTTP(rec, req)

	return &http.Response{
		StatusCode: rec.Code,
		Status:     fmt.Sprintf("%d %s", rec.Code, http.StatusText(rec.Code)),
		Header:     rec.Result().Header.Clone(),
		Body:       io.NopCloser(strings.NewReader(rec.Body.String())),
		Request:    req,
	}, nil
}

func TestHTTPTaskLifecycleCompletesSuccessfully(t *testing.T) {
	// 验证任务可以通过完整 HTTP 链路被创建、执行并成功落库。
	rt := newTestRuntime(t)

	created, err := rt.client.AddTask("demo", "echo ok")
	if err != nil {
		t.Fatalf("AddTask() error = %v", err)
	}

	submitted, err := rt.client.SubmitTask(created.ID)
	if err != nil {
		t.Fatalf("SubmitTask() error = %v", err)
	}

	if submitted.Status != task.StatusPending {
		t.Fatalf("submitted status = %s, want %s", submitted.Status, task.StatusPending)
	}

	finished := waitForTaskStatus(t, rt.client, created.ID, task.StatusSucceeded)
	if finished.Output != "ok" {
		t.Fatalf("output = %q, want %q", finished.Output, "ok")
	}
	if finished.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1", finished.Attempts)
	}

	rt.assertNoEventErrors(t)
}

func TestHTTPTaskLifecycleRetriesAfterFailure(t *testing.T) {
	// 验证任务首次失败后会自动重试，并在后续成功完成。
	rt := newTestRuntime(t)

	flagPath := filepath.Join(t.TempDir(), "retry-flag")
	scriptPath := filepath.Join(t.TempDir(), "retry-once.sh")
	script := fmt.Sprintf(`#!/usr/bin/env bash
if [ -f %q ]; then
  printf "recovered"
else
  touch %q
  printf "first-fail" >&2
  exit 1
fi
`, flagPath, flagPath)
	if err := os.WriteFile(scriptPath, []byte(script), 0755); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	created, err := rt.client.AddTask("retry task", scriptPath)
	if err != nil {
		t.Fatalf("AddTask() error = %v", err)
	}

	if _, err := rt.client.SubmitTask(created.ID); err != nil {
		t.Fatalf("SubmitTask() error = %v", err)
	}

	finished := waitForTaskStatus(t, rt.client, created.ID, task.StatusSucceeded)
	if finished.Output != "recovered" {
		t.Fatalf("output = %q, want %q", finished.Output, "recovered")
	}
	if finished.Attempts != 2 {
		t.Fatalf("attempts = %d, want 2", finished.Attempts)
	}

	rt.assertNoEventErrors(t)
}
