# History

This project is being rebuilt from an earlier local-only version that was lost after the workspace was removed from disk.

The current recovery starts from a simple first iteration:

- CRUD-only CLI
- file-backed task storage
- JSON data file in `data/tasks.json`

The next iteration starts to add `run`:

- tasks can keep a command
- `todo run <task-id>` submits a task to the executor
- only `retry` tasks can be retried
- task status moves through ready, queued, running, retry, success or failed
- output and error are written back through event handling
- active tasks are protected from delete while in queued or running
- `failed` is terminal and must be reset to `ready` before rerun
- retry dispatch rollback restores the previous stored retry state instead of dropping history

Later iterations can add batch task submission, configurable worker concurrency, scheduling, worker coordination, and shutdown handling.
