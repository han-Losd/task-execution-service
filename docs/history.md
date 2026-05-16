# History

This project is being rebuilt from an earlier local-only version that was lost after the workspace was removed from disk.

The current recovery starts from a simple first iteration:

- CRUD-only CLI
- file-backed task storage
- JSON data file in `data/tasks.json`

The next iteration starts to add `run`:

- tasks can keep a command
- `todo run <task-id>` runs the command directly
- output and error are written back to the task

Later iterations can add scheduling, worker coordination, retries, and shutdown handling.
