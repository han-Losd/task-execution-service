package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"todo/task"
)

type Client struct {
	baseURL    string
	httpClient *http.Client
}

type errorResponse struct {
	Error string `json:"error"`
}

type createTaskRequest struct {
	Title   string `json:"title"`
	Command string `json:"command"`
}

type createTasksExportRequest struct {
	Title      string `json:"title"`
	AutoSubmit bool   `json:"auto_submit"`
}

type updateTaskRequest struct {
	Title   string `json:"title"`
	Status  string `json:"status"`
	Command string `json:"command"`
}

func New(baseURL string) *Client {
	return NewWithHTTPClient(baseURL, http.DefaultClient)
}

func NewWithHTTPClient(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: httpClient,
	}
}

func (c *Client) AddTask(title, command string) (task.Task, error) {
	var created task.Task
	if err := c.doJSON(http.MethodPost, "/tasks", createTaskRequest{
		Title:   title,
		Command: command,
	}, &created); err != nil {
		return task.Task{}, err
	}

	return created, nil
}

func (c *Client) CreateTasksExport(title string, autoSubmit bool) (task.Task, error) {
	var created task.Task
	if err := c.doJSON(http.MethodPost, "/exports/tasks", createTasksExportRequest{
		Title:      title,
		AutoSubmit: autoSubmit,
	}, &created); err != nil {
		return task.Task{}, err
	}

	return created, nil
}

func (c *Client) ListTasks() ([]task.Task, error) {
	var tasks []task.Task
	if err := c.doJSON(http.MethodGet, "/tasks", nil, &tasks); err != nil {
		return nil, err
	}

	return tasks, nil
}

func (c *Client) GetTask(id int) (task.Task, error) {
	var current task.Task
	if err := c.doJSON(http.MethodGet, fmt.Sprintf("/tasks/%d", id), nil, &current); err != nil {
		return task.Task{}, err
	}

	return current, nil
}

func (c *Client) UpdateTask(id int, title, status, command string) (task.Task, error) {
	var current task.Task
	if err := c.doJSON(http.MethodPatch, fmt.Sprintf("/tasks/%d", id), updateTaskRequest{
		Title:   title,
		Status:  status,
		Command: command,
	}, &current); err != nil {
		return task.Task{}, err
	}

	return current, nil
}

func (c *Client) DeleteTask(id int) error {
	return c.doJSON(http.MethodDelete, fmt.Sprintf("/tasks/%d", id), nil, nil)
}

func (c *Client) SubmitTask(id int) (task.Task, error) {
	var current task.Task
	if err := c.doJSON(http.MethodPost, fmt.Sprintf("/tasks/%d/submit", id), map[string]string{}, &current); err != nil {
		return task.Task{}, err
	}

	return current, nil
}

func (c *Client) doJSON(method, path string, body any, target any) error {
	var reqBody io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("%s %s: encode request: %w", method, c.baseURL+path, err)
		}
		reqBody = bytes.NewReader(payload)
	}

	req, err := http.NewRequest(method, c.baseURL+path, reqBody)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, c.baseURL+path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		var apiErr errorResponse
		if err := json.NewDecoder(resp.Body).Decode(&apiErr); err == nil && apiErr.Error != "" {
			return fmt.Errorf("%s %s: %s", method, c.baseURL+path, apiErr.Error)
		}

		return fmt.Errorf("%s %s: unexpected status %s", method, c.baseURL+path, resp.Status)
	}

	if target == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}

	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		return fmt.Errorf("%s %s: decode response: %w", method, c.baseURL+path, err)
	}

	return nil
}
