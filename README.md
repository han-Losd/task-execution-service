# todo

A small CLI for managing todo tasks.

## Commands

```text
todo add "write readme" "echo hello"
todo list
todo get <task-id>
todo update <task-id> "new title" [status] [command]
todo update <task-id> ready [command]
todo delete <task-id>
todo run <task-id>
```

- `run` only accepts tasks in `ready`
- `update <task-id> ... ready` resets a non-active task back to `ready`
- active tasks in `queued` or `running` cannot be deleted or edited
- `failed` is terminal; rerun requires explicitly resetting the task to `ready`

## Data

Tasks are stored in `data/tasks.json`.

## Status

The current version supports queued task execution:

- `ready`
- `queued`
- `running`
- `success`
- `failed`

Status meaning in the current model:

- `ready`: task is editable and can be submitted with `run`
- `queued`: task has been accepted by the executor and is waiting in the in-memory queue, including automatic retries
- `running`: the executor has started processing the task
- `success`: command finished successfully
- `failed`: task reached its retry limit and is no longer retriable

## Notes

- `attempts` is incremented when a queued task is confirmed as `running`
- failed attempts below the retry limit are automatically requeued
- startup recovery converts stale `running` tasks back to `queued` and resumes queued work
- this version is still a short-lived CLI process; long-running service mode is not done yet
