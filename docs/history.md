# History

This project is being rebuilt from an earlier local-only version that was lost after the workspace was removed from disk.

The current recovery starts from a simple first iteration:

- CRUD-only CLI
- file-backed task storage
- JSON data file in `data/tasks.json`

The next iteration starts to add `run`:

- tasks can keep a command
- `todo run <task-id>` submits a task to the executor
- failed attempts below the retry limit are automatically requeued
- task status moves through ready, queued, running, success or failed
- output and error are written back through event handling
- startup recovery moves stale `running` tasks back to `queued` and resumes queued work
- active tasks are protected from delete while in queued or running
- `failed` is terminal and must be reset to `ready` before rerun
- requeue dispatch failures leave the task in `queued` for later recovery

Later iterations can add batch task submission, configurable worker concurrency, scheduling, worker coordination, and shutdown handling.
