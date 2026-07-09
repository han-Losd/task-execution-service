CREATE TABLE tasks (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  title VARCHAR(255) NOT NULL,
  type VARCHAR(64) NOT NULL DEFAULT 'command',
  status VARCHAR(32) NOT NULL,
  command TEXT NOT NULL,
  output MEDIUMTEXT NOT NULL,
  error_msg MEDIUMTEXT NOT NULL,
  result_path TEXT NOT NULL,
  attempts INT NOT NULL DEFAULT 0,
  max_attempts INT NOT NULL DEFAULT 3,
  created_at DATETIME(6) NOT NULL,
  updated_at DATETIME(6) NOT NULL,
  finished_at DATETIME(6) NULL,
  INDEX idx_tasks_status (status),
  INDEX idx_tasks_updated_at (updated_at)
);
