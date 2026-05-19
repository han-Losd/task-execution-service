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

The current iteration starts to separate runtime ownership from CLI commands:

- `todo serve` becomes the explicit long-running runtime entrypoint
- recovery, event processing, and graceful shutdown move under `serve`
- `run` now persists a task into `queued` first, instead of requiring same-process executor submission
- `queued` now represents a persisted pending-execution state, rather than immediate same-process dispatch
- store writes now use atomic temp-file replacement
- `serve` now uses a local lock file to prevent multiple runtime instances
- queued execution is still local to the serve process; network transport and client/server separation are not implemented yet
