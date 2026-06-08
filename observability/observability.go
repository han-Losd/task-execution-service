package observability

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	RequestIDHeader = "X-Request-Id"
	TraceIDHeader   = "X-Trace-Id"
)

type contextKey string

const (
	requestIDKey contextKey = "request_id"
	traceIDKey   contextKey = "trace_id"
)

type Metrics struct {
	mu sync.Mutex

	httpRequestsTotal      map[string]int64
	httpRequestDurationCnt map[string]int64
	httpRequestDurationSum map[string]float64
	taskOperationsTotal    map[string]int64
	taskTransitionsTotal   map[string]int64
	executorEventsTotal    map[string]int64
}

func NewMetrics() *Metrics {
	return &Metrics{
		httpRequestsTotal:      make(map[string]int64),
		httpRequestDurationCnt: make(map[string]int64),
		httpRequestDurationSum: make(map[string]float64),
		taskOperationsTotal:    make(map[string]int64),
		taskTransitionsTotal:   make(map[string]int64),
		executorEventsTotal:    make(map[string]int64),
	}
}

func (m *Metrics) RecordHTTPRequest(method, route string, statusCode int, duration time.Duration) {
	if m == nil {
		return
	}

	labels := labelsKey(
		"method", method,
		"route", route,
		"status", fmt.Sprintf("%d", statusCode),
	)

	m.mu.Lock()
	defer m.mu.Unlock()

	m.httpRequestsTotal[labels]++
	m.httpRequestDurationCnt[labels]++
	m.httpRequestDurationSum[labels] += duration.Seconds()
}

func (m *Metrics) RecordTaskOperation(operation, result string) {
	if m == nil {
		return
	}

	labels := labelsKey("operation", operation, "result", result)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.taskOperationsTotal[labels]++
}

func (m *Metrics) RecordTaskTransition(from, to string) {
	if m == nil {
		return
	}

	labels := labelsKey("from", from, "to", to)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.taskTransitionsTotal[labels]++
}

func (m *Metrics) RecordExecutorEvent(eventType string) {
	if m == nil {
		return
	}

	labels := labelsKey("type", eventType)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.executorEventsTotal[labels]++
}

func (m *Metrics) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")

		m.mu.Lock()
		defer m.mu.Unlock()

		writeCounterSeries(w, "todo_http_requests_total", "Total HTTP requests.", m.httpRequestsTotal)
		writeCounterSeries(w, "todo_http_request_duration_seconds_count", "HTTP request duration sample count.", m.httpRequestDurationCnt)
		writeFloatCounterSeries(w, "todo_http_request_duration_seconds_sum", "HTTP request duration sample sum.", m.httpRequestDurationSum)
		writeCounterSeries(w, "todo_task_operations_total", "Task operation results.", m.taskOperationsTotal)
		writeCounterSeries(w, "todo_task_transitions_total", "Task lifecycle transitions.", m.taskTransitionsTotal)
		writeCounterSeries(w, "todo_executor_events_total", "Executor event totals.", m.executorEventsTotal)
	}
}

func WithRequestTrace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := strings.TrimSpace(r.Header.Get(RequestIDHeader))
		if requestID == "" {
			requestID = newID()
		}

		traceID := strings.TrimSpace(r.Header.Get(TraceIDHeader))
		if traceID == "" {
			traceID = requestID
		}

		w.Header().Set(RequestIDHeader, requestID)
		w.Header().Set(TraceIDHeader, traceID)

		ctx := context.WithValue(r.Context(), requestIDKey, requestID)
		ctx = context.WithValue(ctx, traceIDKey, traceID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func RequestIDFromContext(ctx context.Context) string {
	value, _ := ctx.Value(requestIDKey).(string)
	return value
}

func TraceIDFromContext(ctx context.Context) string {
	value, _ := ctx.Value(traceIDKey).(string)
	return value
}

func newID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func labelsKey(kv ...string) string {
	parts := make([]string, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, fmt.Sprintf(`%s="%s"`, kv[i], escapeLabelValue(kv[i+1])))
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func escapeLabelValue(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	return value
}

func writeCounterSeries(w http.ResponseWriter, name, help string, series map[string]int64) {
	_, _ = fmt.Fprintf(w, "# HELP %s %s\n", name, help)
	_, _ = fmt.Fprintf(w, "# TYPE %s counter\n", name)
	for _, key := range sortedSeriesKeysInt(series) {
		_, _ = fmt.Fprintf(w, "%s{%s} %d\n", name, key, series[key])
	}
}

func writeFloatCounterSeries(w http.ResponseWriter, name, help string, series map[string]float64) {
	_, _ = fmt.Fprintf(w, "# HELP %s %s\n", name, help)
	_, _ = fmt.Fprintf(w, "# TYPE %s counter\n", name)
	for _, key := range sortedSeriesKeysFloat(series) {
		_, _ = fmt.Fprintf(w, "%s{%s} %f\n", name, key, series[key])
	}
}

func sortedSeriesKeysInt(series map[string]int64) []string {
	keys := make([]string, 0, len(series))
	for key := range series {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedSeriesKeysFloat(series map[string]float64) []string {
	keys := make([]string, 0, len(series))
	for key := range series {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
