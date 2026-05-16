# todo

A small CLI for managing todo tasks.

## Commands

```text
todo add "write readme" "echo hello"
todo list
todo get <task-id>
todo update <task-id> "new title" [status] [command]
todo delete <task-id>
todo run <task-id>
```

## Data

Tasks are stored in `data/tasks.json`.

## Status

The current version supports simple task execution:

- `new`
- `running`
- `done`
- `failed`
