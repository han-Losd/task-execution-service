package client

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAddTask(t *testing.T) {
	apiClient := New("http://todo.test")
	apiClient.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodPost || r.URL.Path != "/tasks" {
				t.Fatalf("request = %s %s, want POST /tasks", r.Method, r.URL.Path)
			}

			return jsonResponse(http.StatusCreated, `{"id":1,"title":"demo","status":"ready","command":"echo ok","output":"","error_msg":"","attempts":0,"max_attempts":3}`), nil
		}),
	}

	current, err := apiClient.AddTask("demo", "echo ok")
	if err != nil {
		t.Fatalf("AddTask() error = %v", err)
	}

	if current.ID != 1 || current.Title != "demo" {
		t.Fatalf("AddTask() = %#v, want created task", current)
	}
}

func TestListTasks(t *testing.T) {
	apiClient := New("http://todo.test")
	apiClient.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.URL.Path != "/tasks" {
				t.Fatalf("request = %s %s, want GET /tasks", r.Method, r.URL.Path)
			}

			return jsonResponse(http.StatusOK, `[{"id":1,"title":"demo","status":"ready","command":"echo ok","output":"","error_msg":"","attempts":0,"max_attempts":3}]`), nil
		}),
	}
	tasks, err := apiClient.ListTasks()
	if err != nil {
		t.Fatalf("ListTasks() error = %v", err)
	}

	if len(tasks) != 1 || tasks[0].ID != 1 || tasks[0].Status != "ready" {
		t.Fatalf("ListTasks() = %#v, want one ready task", tasks)
	}
}

func TestGetTask(t *testing.T) {
	apiClient := New("http://todo.test")
	apiClient.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.URL.Path != "/tasks/1" {
				t.Fatalf("request = %s %s, want GET /tasks/1", r.Method, r.URL.Path)
			}

			return jsonResponse(http.StatusOK, `{"id":1,"title":"demo","status":"ready","command":"echo ok","output":"","error_msg":"","attempts":0,"max_attempts":3}`), nil
		}),
	}

	current, err := apiClient.GetTask(1)
	if err != nil {
		t.Fatalf("GetTask() error = %v", err)
	}

	if current.ID != 1 || current.Title != "demo" {
		t.Fatalf("GetTask() = %#v, want task 1", current)
	}
}

func TestDeleteTask(t *testing.T) {
	apiClient := New("http://todo.test")
	apiClient.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodDelete || r.URL.Path != "/tasks/1" {
				t.Fatalf("request = %s %s, want DELETE /tasks/1", r.Method, r.URL.Path)
			}

			return &http.Response{
				StatusCode: http.StatusNoContent,
				Status:     http.StatusText(http.StatusNoContent),
				Body:       io.NopCloser(bytes.NewBuffer(nil)),
			}, nil
		}),
	}

	if err := apiClient.DeleteTask(1); err != nil {
		t.Fatalf("DeleteTask() error = %v", err)
	}
}

func TestRunTaskReturnsAPIError(t *testing.T) {
	apiClient := New("http://todo.test")
	apiClient.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusNotFound, `{"error":"run task 9: not found"}`), nil
		}),
	}
	_, err := apiClient.RunTask(9)
	if err == nil || !strings.Contains(err.Error(), "run task 9: not found") {
		t.Fatalf("RunTask() error = %v, want not-found message", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func jsonResponse(statusCode int, body string) *http.Response {
	return &http.Response{
		StatusCode: statusCode,
		Status:     http.StatusText(statusCode),
		Header: http.Header{
			"Content-Type": []string{"application/json"},
		},
		Body: io.NopCloser(bytes.NewBufferString(body)),
	}
}
