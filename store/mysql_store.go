package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"todo/task"
)

const defaultTasksTable = "tasks"

type MySQLStore struct {
	db        *sql.DB
	tableName string
}

func NewMySQLStore(db *sql.DB) *MySQLStore {
	return NewMySQLStoreWithTable(db, defaultTasksTable)
}

func NewMySQLStoreWithTable(db *sql.DB, tableName string) *MySQLStore {
	if tableName == "" {
		tableName = defaultTasksTable
	}

	return &MySQLStore{
		db:        db,
		tableName: tableName,
	}
}

func (s *MySQLStore) Create(newTask task.Task) (task.Task, error) {
	if s.db == nil {
		return task.Task{}, errors.New("mysql store: nil db")
	}

	now := time.Now().UTC()
	if newTask.CreatedAt.IsZero() {
		newTask.CreatedAt = now
	}
	if newTask.UpdatedAt.IsZero() {
		newTask.UpdatedAt = now
	}

	query := fmt.Sprintf(`
INSERT INTO %s
	(title, type, status, command, output, error_msg, result_path, attempts, max_attempts, created_at, updated_at, finished_at)
VALUES
	(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, s.tableName)

	result, err := s.db.Exec(
		query,
		newTask.Title,
		newTask.Type,
		newTask.Status,
		newTask.Command,
		newTask.Output,
		newTask.ErrorMsg,
		newTask.ResultPath,
		newTask.Attempts,
		newTask.MaxAttempts,
		newTask.CreatedAt,
		newTask.UpdatedAt,
		newTask.FinishedAt,
	)
	if err != nil {
		return task.Task{}, err
	}

	insertedID, err := result.LastInsertId()
	if err != nil {
		return task.Task{}, err
	}

	newTask.ID = int(insertedID)
	return newTask, nil
}

func (s *MySQLStore) GetByID(id int) (task.Task, error) {
	if s.db == nil {
		return task.Task{}, errors.New("mysql store: nil db")
	}

	query := fmt.Sprintf(`
SELECT id, title, type, status, command, output, error_msg, result_path, attempts, max_attempts, created_at, updated_at, finished_at
FROM %s
WHERE id = ?`, s.tableName)

	var current task.Task
	err := s.db.QueryRow(query, id).Scan(
		&current.ID,
		&current.Title,
		&current.Type,
		&current.Status,
		&current.Command,
		&current.Output,
		&current.ErrorMsg,
		&current.ResultPath,
		&current.Attempts,
		&current.MaxAttempts,
		&current.CreatedAt,
		&current.UpdatedAt,
		&current.FinishedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return task.Task{}, ErrTaskNotFound
	}
	if err != nil {
		return task.Task{}, err
	}

	return current, nil
}

func (s *MySQLStore) List() ([]task.Task, error) {
	return s.listByStatus("")
}

func (s *MySQLStore) UpdateTask(updated task.Task) (task.Task, error) {
	if s.db == nil {
		return task.Task{}, errors.New("mysql store: nil db")
	}

	existing, err := s.GetByID(updated.ID)
	if err != nil {
		return task.Task{}, err
	}

	if updated.CreatedAt.IsZero() {
		updated.CreatedAt = existing.CreatedAt
	}
	updated.UpdatedAt = time.Now().UTC()

	query := fmt.Sprintf(`
UPDATE %s
SET title = ?, type = ?, status = ?, command = ?, output = ?, error_msg = ?, result_path = ?, attempts = ?, max_attempts = ?, updated_at = ?, finished_at = ?
WHERE id = ?`, s.tableName)

	result, err := s.db.Exec(
		query,
		updated.Title,
		updated.Type,
		updated.Status,
		updated.Command,
		updated.Output,
		updated.ErrorMsg,
		updated.ResultPath,
		updated.Attempts,
		updated.MaxAttempts,
		updated.UpdatedAt,
		updated.FinishedAt,
		updated.ID,
	)
	if err != nil {
		return task.Task{}, err
	}

	if err := ensureRowsAffected(result, ErrTaskNotFound); err != nil {
		return task.Task{}, err
	}

	return updated, nil
}

func (s *MySQLStore) Delete(id int) error {
	if s.db == nil {
		return errors.New("mysql store: nil db")
	}

	query := fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, s.tableName)
	result, err := s.db.Exec(query, id)
	if err != nil {
		return err
	}

	return ensureRowsAffected(result, ErrTaskNotFound)
}

func (s *MySQLStore) ListPending() ([]task.Task, error) {
	return s.listByStatus(task.StatusPending)
}

func (s *MySQLStore) RecoverInterruptedTasks() error {
	if s.db == nil {
		return errors.New("mysql store: nil db")
	}

	query := fmt.Sprintf(`
UPDATE %s
SET status = ?,
    error_msg = CASE
        WHEN error_msg = '' THEN ?
        WHEN error_msg IS NULL THEN ?
        ELSE CONCAT(error_msg, '; ', ?)
    END,
    updated_at = ?
WHERE status IN (?, ?)`, s.tableName)

	_, err := s.db.Exec(
		query,
		task.StatusPending,
		"recovered from interrupted execution",
		"recovered from interrupted execution",
		"recovered from interrupted execution",
		time.Now().UTC(),
		task.StatusQueued,
		task.StatusRunning,
	)
	return err
}

func (s *MySQLStore) MarkPending(id int, fromStatus string, patch PendingPatch) (task.Task, error) {
	if s.db == nil {
		return task.Task{}, errors.New("mysql store: nil db")
	}

	current, err := s.GetByID(id)
	if err != nil {
		return task.Task{}, err
	}
	if current.Status != fromStatus {
		return task.Task{}, ErrStatusConflict
	}

	if patch.ResetAttempts {
		current.Attempts = 0
	}
	if patch.ClearOutput {
		current.Output = ""
	}
	if patch.ClearError {
		current.ErrorMsg = ""
	}
	if patch.ErrorMsg != "" {
		if patch.AppendError && current.ErrorMsg != "" {
			current.ErrorMsg = fmt.Sprintf("%s; %s", current.ErrorMsg, patch.ErrorMsg)
		} else {
			current.ErrorMsg = patch.ErrorMsg
		}
	}

	current.Status = task.StatusPending
	current.UpdatedAt = time.Now().UTC()

	query := fmt.Sprintf(`
UPDATE %s
SET status = ?, output = ?, error_msg = ?, attempts = ?, updated_at = ?
WHERE id = ? AND status = ?`, s.tableName)

	result, err := s.db.Exec(
		query,
		current.Status,
		current.Output,
		current.ErrorMsg,
		current.Attempts,
		current.UpdatedAt,
		id,
		fromStatus,
	)
	if err != nil {
		return task.Task{}, err
	}
	if err := ensureTransition(result, id, s.GetByID); err != nil {
		return task.Task{}, err
	}

	return current, nil
}

func (s *MySQLStore) MarkQueued(id int) (task.Task, error) {
	return s.transitionStatus(id, task.StatusPending, task.StatusQueued)
}

func (s *MySQLStore) MarkRunning(id int) (task.Task, error) {
	if s.db == nil {
		return task.Task{}, errors.New("mysql store: nil db")
	}

	query := fmt.Sprintf(`
UPDATE %s
SET status = ?, attempts = attempts + 1, updated_at = ?
WHERE id = ? AND status = ?`, s.tableName)

	result, err := s.db.Exec(query, task.StatusRunning, time.Now().UTC(), id, task.StatusQueued)
	if err != nil {
		return task.Task{}, err
	}
	if err := ensureTransition(result, id, s.GetByID); err != nil {
		return task.Task{}, err
	}

	return s.GetByID(id)
}

func (s *MySQLStore) MarkFailed(id int, fromStatus, reason string) (task.Task, error) {
	if s.db == nil {
		return task.Task{}, errors.New("mysql store: nil db")
	}

	current, err := s.GetByID(id)
	if err != nil {
		return task.Task{}, err
	}
	if current.Status != fromStatus {
		return task.Task{}, ErrStatusConflict
	}

	if reason != "" {
		if current.ErrorMsg == "" {
			current.ErrorMsg = reason
		} else {
			current.ErrorMsg = fmt.Sprintf("%s; %s", current.ErrorMsg, reason)
		}
	}
	current.Status = task.StatusFailed
	current.UpdatedAt = time.Now().UTC()

	query := fmt.Sprintf(`
UPDATE %s
SET status = ?, error_msg = ?, updated_at = ?
WHERE id = ? AND status = ?`, s.tableName)

	result, err := s.db.Exec(query, current.Status, current.ErrorMsg, current.UpdatedAt, id, fromStatus)
	if err != nil {
		return task.Task{}, err
	}
	if err := ensureTransition(result, id, s.GetByID); err != nil {
		return task.Task{}, err
	}

	return current, nil
}

func (s *MySQLStore) CompleteTask(id int, nextStatus, output, errorMsg, resultPath string, finishedAt *time.Time) (task.Task, error) {
	if s.db == nil {
		return task.Task{}, errors.New("mysql store: nil db")
	}

	query := fmt.Sprintf(`
UPDATE %s
SET status = ?, output = ?, error_msg = ?, result_path = ?, updated_at = ?, finished_at = ?
WHERE id = ? AND status = ?`, s.tableName)

	result, err := s.db.Exec(query, nextStatus, output, errorMsg, resultPath, time.Now().UTC(), finishedAt, id, task.StatusRunning)
	if err != nil {
		return task.Task{}, err
	}
	if err := ensureTransition(result, id, s.GetByID); err != nil {
		return task.Task{}, err
	}

	return s.GetByID(id)
}

func (s *MySQLStore) listByStatus(status string) ([]task.Task, error) {
	if s.db == nil {
		return nil, errors.New("mysql store: nil db")
	}

	query := fmt.Sprintf(`
SELECT id, title, type, status, command, output, error_msg, result_path, attempts, max_attempts, created_at, updated_at, finished_at
FROM %s`, s.tableName)
	args := []any{}
	if status != "" {
		query += "\nWHERE status = ?"
		args = append(args, status)
	}
	query += "\nORDER BY id"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := make([]task.Task, 0)
	for rows.Next() {
		var current task.Task
		if err := rows.Scan(
			&current.ID,
			&current.Title,
			&current.Type,
			&current.Status,
			&current.Command,
			&current.Output,
			&current.ErrorMsg,
			&current.ResultPath,
			&current.Attempts,
			&current.MaxAttempts,
			&current.CreatedAt,
			&current.UpdatedAt,
			&current.FinishedAt,
		); err != nil {
			return nil, err
		}
		tasks = append(tasks, current)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return tasks, nil
}

func (s *MySQLStore) transitionStatus(id int, fromStatus, toStatus string) (task.Task, error) {
	if s.db == nil {
		return task.Task{}, errors.New("mysql store: nil db")
	}

	query := fmt.Sprintf(`
UPDATE %s
SET status = ?, updated_at = ?
WHERE id = ? AND status = ?`, s.tableName)

	result, err := s.db.Exec(query, toStatus, time.Now().UTC(), id, fromStatus)
	if err != nil {
		return task.Task{}, err
	}
	if err := ensureTransition(result, id, s.GetByID); err != nil {
		return task.Task{}, err
	}

	return s.GetByID(id)
}

func ensureRowsAffected(result sql.Result, zeroRowsErr error) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return zeroRowsErr
	}
	return nil
}

func ensureTransition(result sql.Result, id int, lookup func(int) (task.Task, error)) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}

	_, lookupErr := lookup(id)
	if errors.Is(lookupErr, ErrTaskNotFound) {
		return ErrTaskNotFound
	}
	if lookupErr != nil {
		return lookupErr
	}

	return ErrStatusConflict
}
