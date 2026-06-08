# MySQL Store Draft

当前项目的 MySQL 接入先保持为单机 runtime + MySQL 持久化，不在这一阶段引入多节点调度。

## `tasks` 表草案

```sql
CREATE TABLE tasks (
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
  INDEX idx_tasks_status (status),
  INDEX idx_tasks_updated_at (updated_at)
);
```

## 字段映射

| Go `task.Task` | MySQL column |
| --- | --- |
| `ID` | `id` |
| `Title` | `title` |
| `Status` | `status` |
| `Command` | `command` |
| `Output` | `output` |
| `ErrorMsg` | `error_msg` |
| `Attempts` | `attempts` |
| `MaxAttempts` | `max_attempts` |
| `CreatedAt` | `created_at` |
| `UpdatedAt` | `updated_at` |

## Store 方法到 SQL 动作

| Store method | SQL shape |
| --- | --- |
| `GetByID` | `SELECT ... WHERE id = ?` |
| `List` | `SELECT ... ORDER BY id` |
| `ListPending` | `SELECT ... WHERE status = 'pending'` |
| `Create` | `INSERT INTO tasks (...) VALUES (...)` |
| `UpdateTask` | `UPDATE tasks SET ... WHERE id = ?` |
| `Delete` | `DELETE FROM tasks WHERE id = ?` |
| `RecoverInterruptedTasks` | `UPDATE tasks SET status='pending' ... WHERE status IN ('queued', 'running')` |
| `MarkPending` | `UPDATE tasks SET ... WHERE id = ? AND status = ?` |
| `MarkQueued` | `UPDATE tasks SET status='queued' WHERE id = ? AND status = 'pending'` |
| `MarkRunning` | `UPDATE tasks SET status='running', attempts = attempts + 1 WHERE id = ? AND status = 'queued'` |
| `MarkFailed` | `UPDATE tasks SET status='failed', error_msg = ? WHERE id = ? AND status = ?` |
| `CompleteTask` | `UPDATE tasks SET status=?, output=?, error_msg=? WHERE id = ? AND status = 'running'` |

## 当前阶段边界

- 默认运行路径仍然使用 file store。
- 项目已经内置 `github.com/go-sql-driver/mysql` 依赖。
- 当 `TODO_STORE_BACKEND=mysql` 时，需要额外提供 `TODO_MYSQL_DRIVER` 和 `TODO_MYSQL_DSN`。
- 如果要运行 `MySQLStore` 测试，可以设置 `TODO_MYSQL_TEST_DSN` 后执行 `go test ./store`.
