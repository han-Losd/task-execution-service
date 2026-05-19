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
- task status now moves through ready, pending, queued, running, succeeded or failed
- output and error are written back through event handling
- startup recovery moves stale `queued` and `running` tasks back to `pending` and resumes pending work
- active tasks are protected from delete while in pending, queued or running
- `failed` is terminal and must be reset to `ready` before rerun
- requeue dispatch failures leave the task in `pending` for later recovery

Later iterations can add batch task submission, configurable worker concurrency, scheduling, worker coordination, and shutdown handling.

The current iteration starts to separate runtime ownership from CLI commands:

- `todo serve` becomes the explicit long-running runtime entrypoint
- recovery, event processing, and graceful shutdown move under `serve`
- `run` now persists a task into `pending` first, then promotes it to `queued` only after successful executor submission
- `pending` now represents accepted-but-not-yet-queued execution intent, while `queued` is reserved for executor-admitted tasks
- store writes now use atomic temp-file replacement
- `serve` now uses a local lock file to prevent multiple runtime instances
- queued execution is still local to the serve process; network transport and client/server separation are not implemented yet
