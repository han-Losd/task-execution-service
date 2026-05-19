# todo

A small CLI for managing todo tasks.

This version introduces an explicit long-running `serve` mode and starts separating
command-line entrypoints from runtime ownership.

## Commands

```text
todo serve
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
- `serve` starts the long-running executor/runtime and resumes queued work

## Data

Tasks are stored in `data/tasks.json`.

`todo serve` also creates `data/serve.lock` to prevent multiple local runtime
instances from starting at the same time.

## Status

The current version supports queued task execution:

- `ready`
- `queued`
- `running`
- `success`
- `failed`

Status meaning in the current model:

- `ready`: task is editable and can be submitted with `run`
- `queued`: task has been accepted by the system and persisted as pending execution
- `running`: the executor has started processing the task
- `success`: command finished successfully
- `failed`: task reached its retry limit and is no longer retriable

## Current Behavior

- `attempts` is incremented when a queued task is confirmed as `running`
- failed attempts below the retry limit are automatically requeued
- startup recovery converts stale `running` tasks back to `queued`
- `serve` resumes persisted queued work into its local executor when it starts
- `run` now persists a task as `queued`; the long-running `serve` process is responsible for execution
- store writes use atomic temp-file replacement to reduce the risk of corrupting `tasks.json`
- this version now has a local long-running `serve` mode, but it does not yet include a network/client-server control plane

## What Changed In This Iteration

- added an explicit `todo serve` runtime entrypoint
- moved recovery, executor startup, event processing, and graceful shutdown under `serve`
- decoupled `queued` persistence from same-process executor submission
- kept retry and resume behavior under the runtime-owned executor flow
- hardened file persistence with atomic store writes
- added local single-instance protection for `serve`
