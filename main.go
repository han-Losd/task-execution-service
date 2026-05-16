package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"todo/service"
	"todo/store"
	"todo/task"
)

func main() {
	st := store.New("data/tasks.json")
	srv := service.New(st)

	if err := run(srv, os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
		printUsage()
		os.Exit(1)
	}
}

func run(srv *service.Service, args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}

	switch args[0] {
	case "add":
		return add(srv, args[1:])
	case "list":
		return list(srv)
	case "get":
		return get(srv, args[1:])
	case "update":
		return update(srv, args[1:])
	case "delete":
		return del(srv, args[1:])
	case "help":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func add(srv *service.Service, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("add command requires a title")
	}

	t, err := srv.Add(args[0])
	if err != nil {
		return err
	}

	fmt.Printf("added task %s\n", t.ID)
	printTask(t)
	return nil
}

func list(srv *service.Service) error {
	tasks, err := srv.List()
	if err != nil {
		return err
	}

	if len(tasks) == 0 {
		fmt.Println("no tasks found")
		return nil
	}

	for _, current := range tasks {
		printTask(current)
	}

	return nil
}

func get(srv *service.Service, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("get command requires a task id")
	}

	t, err := srv.Get(args[0])
	if err != nil {
		return err
	}

	printTask(t)
	return nil
}

func update(srv *service.Service, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("update command requires a task id and title")
	}

	status := ""
	if len(args) > 2 {
		status = args[2]
	}

	t, err := srv.Update(args[0], args[1], status)
	if err != nil {
		return err
	}

	fmt.Printf("updated task %s\n", t.ID)
	printTask(t)
	return nil
}

func del(srv *service.Service, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("delete command requires a task id")
	}

	if err := srv.Delete(args[0]); err != nil {
		return err
	}

	fmt.Printf("deleted task %s\n", args[0])
	return nil
}

func printUsage() {
	lines := []string{
		"todo commands",
		"",
		"  add    \"task title\"",
		"  list",
		"  get    <task-id>",
		"  update <task-id> \"new title\" [status]",
		"  delete <task-id>",
		"",
		"status values",
		"",
		"  new",
		"  done",
	}

	fmt.Println(strings.Join(lines, "\n"))
}

func printTask(current task.Task) {
	fmt.Printf(
		"%s | %s | %s | created %s | updated %s\n",
		current.ID,
		current.Status,
		current.Title,
		formatTime(current.CreatedAt),
		formatTime(current.UpdatedAt),
	)
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return "-"
	}

	return value.Format(time.RFC3339)
}
