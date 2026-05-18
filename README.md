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
todo retry <task-id>
```

- `run` only accepts tasks in `ready`
- `retry` is only used for tasks in `retry`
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
- `retry`
- `success`
- `failed`

Status meaning in the current model:

- `ready`: task is editable and can be submitted with `run`
- `queued`: task has been accepted by the executor and is waiting in the in-memory queue
- `running`: the executor has started processing the task
- `retry`: the last attempt did not finish successfully, but the task can be submitted again
- `success`: command finished successfully
- `failed`: task reached its retry limit and is no longer retriable

## Notes

- `attempts` is incremented when a queued task is confirmed as `running`
- retry dispatch rollback restores the previous stored retry state if submit fails
- this version is still a short-lived CLI process; graceful shutdown and long-running service mode are not done yet
