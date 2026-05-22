# todo

A small CLI for managing todo tasks.

This version introduces an explicit long-running `serve` mode and starts separating
command-line entrypoints from runtime ownership. It now also includes a minimal
HTTP control plane for listing tasks and submitting runs.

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
- active tasks in `pending`, `queued`, or `running` cannot be deleted or edited
- `failed` is terminal; rerun requires explicitly resetting the task to `ready`
- `serve` starts the long-running executor/runtime, resumes pending work, and
  serves HTTP on `127.0.0.1:8080` by default
- `list` and `run` now call that HTTP control plane; the other CLI commands still
  operate locally against the file store

## Data

Tasks are stored in `data/tasks.json`.

`todo serve` also creates `data/serve.lock` to prevent multiple local runtime
instances from starting at the same time.

Set `TODO_SERVER_ADDR` to change the listen address for both `serve` and the
HTTP client used by `list` and `run`.

## Status

The current version supports queued task execution:

- `ready`
- `pending`
- `queued`
- `running`
- `succeeded`
- `failed`

Status meaning in the current model:

- `ready`: task is editable and can be submitted with `run`
- `pending`: task has been accepted for execution but has not yet entered the executor queue
- `queued`: task has been successfully submitted into the executor queue
- `running`: the executor has started processing the task
- `succeeded`: command finished successfully
- `failed`: task reached its retry limit and is no longer retriable

## Current Behavior

- `attempts` is incremented when a queued task is confirmed as `running`
- failed attempts below the retry limit are automatically requeued
- startup recovery converts stale `queued` and `running` tasks back to `pending`
- `serve` resumes persisted pending work into its local executor when it starts
- `run` now persists a task as `pending`; the long-running `serve` process is responsible for dispatching and execution
- store writes use atomic temp-file replacement to reduce the risk of corrupting `tasks.json`
- this version now has a local long-running `serve` mode and a minimal network/client-server control plane for `list` and `run`

## What Changed In This Iteration

- added an explicit `todo serve` runtime entrypoint
- moved recovery, executor startup, event processing, and graceful shutdown under `serve`
- split durable pending state from executor-queued state
- kept retry and resume behavior under the runtime-owned executor flow
- hardened file persistence with atomic store writes
- added local single-instance protection for `serve`
- reintroduced thin `app`, `server`, and `client` packages for `GET /tasks` and `POST /tasks/{id}/run`
