package store

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"todo/task"
)

func TestMySQLStoreCreateAndQuery(t *testing.T) {
	db := openMySQLTestDB(t)
	tableName := createMySQLTestTable(t, db)
	st := NewMySQLStoreWithTable(db, tableName)

	created, err := st.Create(task.Task{
		Title:       "mysql task",
		Status:      task.StatusReady,
		Command:     "echo hello",
		MaxAttempts: 3,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if created.ID == 0 {
		t.Fatal("Create() returned zero ID")
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("Create() timestamps = %+v, want populated timestamps", created)
	}

	current, err := st.GetByID(created.ID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if current.Title != created.Title || current.Command != created.Command {
		t.Fatalf("GetByID() = %+v, want created task fields", current)
	}

	listed, err := st.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("List() = %+v, want single created task", listed)
	}
}

func TestMySQLStoreStatusTransitions(t *testing.T) {
	db := openMySQLTestDB(t)
	tableName := createMySQLTestTable(t, db)
	st := NewMySQLStoreWithTable(db, tableName)

	created, err := st.Create(task.Task{
		Title:       "transition task",
		Status:      task.StatusReady,
		Command:     "echo ok",
		MaxAttempts: 3,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	pending, err := st.MarkPending(created.ID, task.StatusReady, PendingPatch{
		ClearOutput:   true,
		ClearError:    true,
		ResetAttempts: true,
	})
	if err != nil {
		t.Fatalf("MarkPending() error = %v", err)
	}
	if pending.Status != task.StatusPending {
		t.Fatalf("MarkPending() status = %s, want %s", pending.Status, task.StatusPending)
	}

	if _, err := st.MarkQueued(created.ID); err != nil {
		t.Fatalf("MarkQueued() error = %v", err)
	}

	running, err := st.MarkRunning(created.ID)
	if err != nil {
		t.Fatalf("MarkRunning() error = %v", err)
	}
	if running.Status != task.StatusRunning {
		t.Fatalf("MarkRunning() status = %s, want %s", running.Status, task.StatusRunning)
	}
	if running.Attempts != 1 {
		t.Fatalf("MarkRunning() attempts = %d, want 1", running.Attempts)
	}

	finishedAt := time.Now().UTC()
	succeeded, err := st.CompleteTask(created.ID, task.StatusSucceeded, "ok", "", "", &finishedAt)
	if err != nil {
		t.Fatalf("CompleteTask() error = %v", err)
	}
	if succeeded.Status != task.StatusSucceeded {
		t.Fatalf("CompleteTask() status = %s, want %s", succeeded.Status, task.StatusSucceeded)
	}
	if succeeded.Output != "ok" {
		t.Fatalf("CompleteTask() output = %q, want %q", succeeded.Output, "ok")
	}

	if _, err := st.MarkQueued(created.ID); err == nil {
		t.Fatal("MarkQueued() succeeded from succeeded state, want conflict")
	} else if err != ErrStatusConflict {
		t.Fatalf("MarkQueued() error = %v, want ErrStatusConflict", err)
	}
}

func TestMySQLStoreListPendingAndRecoverInterrupted(t *testing.T) {
	db := openMySQLTestDB(t)
	tableName := createMySQLTestTable(t, db)
	st := NewMySQLStoreWithTable(db, tableName)

	for _, seeded := range []task.Task{
		{
			Title:       "pending task",
			Status:      task.StatusPending,
			Command:     "echo pending",
			MaxAttempts: 3,
		},
		{
			Title:       "queued task",
			Status:      task.StatusQueued,
			Command:     "echo queued",
			MaxAttempts: 3,
		},
		{
			Title:       "running task",
			Status:      task.StatusRunning,
			Command:     "echo running",
			MaxAttempts: 3,
		},
	} {
		if _, err := st.Create(seeded); err != nil {
			t.Fatalf("Create(%s) error = %v", seeded.Title, err)
		}
	}

	pendingBefore, err := st.ListPending()
	if err != nil {
		t.Fatalf("ListPending() error = %v", err)
	}
	if len(pendingBefore) != 1 {
		t.Fatalf("ListPending() before recovery count = %d, want 1", len(pendingBefore))
	}

	if err := st.RecoverInterruptedTasks(); err != nil {
		t.Fatalf("RecoverInterruptedTasks() error = %v", err)
	}

	pendingAfter, err := st.ListPending()
	if err != nil {
		t.Fatalf("ListPending() after recovery error = %v", err)
	}
	if len(pendingAfter) != 3 {
		t.Fatalf("ListPending() after recovery count = %d, want 3", len(pendingAfter))
	}

	for _, current := range pendingAfter {
		if current.Title == "queued task" || current.Title == "running task" {
			if !strings.Contains(current.ErrorMsg, "recovered from interrupted execution") {
				t.Fatalf("recovered task error_msg = %q, want recovery marker", current.ErrorMsg)
			}
		}
	}
}

func openMySQLTestDB(t *testing.T) *sql.DB {
	t.Helper()

	dsn := os.Getenv("TODO_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("TODO_MYSQL_TEST_DSN is not set")
	}

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})

	if err := db.Ping(); err != nil {
		t.Fatalf("db.Ping() error = %v", err)
	}

	return db
}

func createMySQLTestTable(t *testing.T, db *sql.DB) string {
	t.Helper()

	tableName := fmt.Sprintf("tasks_test_%d", time.Now().UnixNano())
	query := fmt.Sprintf(`
CREATE TABLE %s (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  title VARCHAR(255) NOT NULL,
  status VARCHAR(32) NOT NULL,
  command TEXT NOT NULL,
  output MEDIUMTEXT NOT NULL,
  error_msg MEDIUMTEXT NOT NULL,
  attempts INT NOT NULL DEFAULT 0,
  max_attempts INT NOT NULL DEFAULT 3,
  created_at DATETIME(6) NOT NULL,
  updated_at DATETIME(6) NOT NULL,
  INDEX idx_%s_status (status),
  INDEX idx_%s_updated_at (updated_at)
)`, tableName, tableName, tableName)
	if _, err := db.Exec(query); err != nil {
		t.Fatalf("create test table error = %v", err)
	}

	t.Cleanup(func() {
		_, _ = db.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s", tableName))
	})

	return tableName
}
