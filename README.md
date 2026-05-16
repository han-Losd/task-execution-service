# todo

A small CLI for managing todo tasks.

## Commands

```text
todo add "write readme"
todo list
todo get <task-id>
todo update <task-id> "new title" [status]
todo delete <task-id>
```

## Data

Tasks are stored in `data/tasks.json`.

## Status

The first version keeps task status simple:

- `new`
- `done`
