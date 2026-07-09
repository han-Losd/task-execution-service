package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"todo/app"
	"todo/observability"
	"todo/service"
)

type Handler struct {
	app     *app.App
	logger  *slog.Logger
	metrics *observability.Metrics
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

func New(appLayer *app.App) http.Handler {
	return NewWithObservability(appLayer, slog.Default(), observability.NewMetrics())
}

func NewWithObservability(appLayer *app.App, logger *slog.Logger, metrics *observability.Metrics) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	if metrics == nil {
		metrics = observability.NewMetrics()
	}

	handler := &Handler{app: appLayer, logger: logger, metrics: metrics}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", handler.metricsHandler)
	mux.HandleFunc("GET /healthz", handler.healthz)
	mux.HandleFunc("POST /exports/tasks", handler.createTasksExport)
	mux.HandleFunc("GET /tasks", handler.listTasks)
	mux.HandleFunc("POST /tasks", handler.addTask)
	mux.HandleFunc("GET /tasks/{id}", handler.getTask)
	mux.HandleFunc("PATCH /tasks/{id}", handler.updateTask)
	mux.HandleFunc("DELETE /tasks/{id}", handler.deleteTask)
	mux.HandleFunc("POST /tasks/{id}/submit", handler.submitTask)
	return observability.WithRequestTrace(handler.instrumentHTTP(mux))
}

func (h *Handler) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) metricsHandler(w http.ResponseWriter, r *http.Request) {
	h.metrics.Handler().ServeHTTP(w, r)
}

func (h *Handler) listTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := h.app.ListTasks()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, tasks)
}

func (h *Handler) addTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	current, err := h.app.AddTask(req.Title, req.Command)
	if err != nil {
		writeError(w, statusCodeForError(err), err)
		return
	}

	writeJSON(w, http.StatusCreated, current)
}

func (h *Handler) createTasksExport(w http.ResponseWriter, r *http.Request) {
	var req createTasksExportRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	current, err := h.app.CreateTasksExport(req.Title, req.AutoSubmit)
	if err != nil {
		writeError(w, statusCodeForError(err), err)
		return
	}

	writeJSON(w, http.StatusCreated, current)
}

func (h *Handler) getTask(w http.ResponseWriter, r *http.Request) {
	id, err := parseTaskID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	current, err := h.app.GetTask(id)
	if err != nil {
		writeError(w, statusCodeForError(err), err)
		return
	}

	writeJSON(w, http.StatusOK, current)
}

func (h *Handler) updateTask(w http.ResponseWriter, r *http.Request) {
	id, err := parseTaskID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var req updateTaskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	current, err := h.app.UpdateTask(id, req.Title, req.Status, req.Command)
	if err != nil {
		writeError(w, statusCodeForError(err), err)
		return
	}

	writeJSON(w, http.StatusOK, current)
}

func (h *Handler) deleteTask(w http.ResponseWriter, r *http.Request) {
	id, err := parseTaskID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	if err := h.app.DeleteTask(id); err != nil {
		writeError(w, statusCodeForError(err), err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) submitTask(w http.ResponseWriter, r *http.Request) {
	id, err := parseTaskID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	current, err := h.app.SubmitTask(id)
	if err != nil {
		writeError(w, statusCodeForError(err), err)
		return
	}

	writeJSON(w, http.StatusOK, current)
}

func parseTaskID(raw string) (int, error) {
	id, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("invalid task id %q", raw)
	}

	return id, nil
}

func decodeJSON(r *http.Request, target any) error {
	if r.Body == nil {
		return nil
	}

	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		return fmt.Errorf("decode request: %w", err)
	}

	return nil
}

func statusCodeForError(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case service.IsCode(err, service.ErrInvalidArgument):
		return http.StatusBadRequest
	case service.IsCode(err, service.ErrNotFound):
		return http.StatusNotFound
	case service.IsCode(err, service.ErrConflict):
		return http.StatusConflict
	case service.IsCode(err, service.ErrUnavailable):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

func writeJSON(w http.ResponseWriter, statusCode int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, statusCode int, err error) {
	if err == nil {
		err = errors.New("unknown error")
	}

	writeJSON(w, statusCode, errorResponse{Error: err.Error()})
}

type responseRecorder struct {
	http.ResponseWriter
	statusCode int
}

func (r *responseRecorder) WriteHeader(statusCode int) {
	r.statusCode = statusCode
	r.ResponseWriter.WriteHeader(statusCode)
}

func (h *Handler) instrumentHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startedAt := time.Now()
		recorder := &responseRecorder{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
		}

		next.ServeHTTP(recorder, r)

		route := r.Pattern
		if route == "" {
			route = r.URL.Path
		}

		duration := time.Since(startedAt)
		h.metrics.RecordHTTPRequest(r.Method, route, recorder.statusCode, duration)
		h.logger.Info(
			"http request completed",
			"method", r.Method,
			"path", r.URL.Path,
			"route", route,
			"status_code", recorder.statusCode,
			"duration_ms", duration.Milliseconds(),
			"request_id", observability.RequestIDFromContext(r.Context()),
			"trace_id", observability.TraceIDFromContext(r.Context()),
		)
	})
}
