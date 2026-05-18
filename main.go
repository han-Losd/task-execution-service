package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"todo/runner"
	"todo/service"
	"todo/store"
	"todo/task"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fileStore := store.NewFileStore("data/tasks.json")
	commandRunner := runner.NewShellRunner()
	executor := service.NewExecutor(1, 10, commandRunner)
	executor.Start(ctx)

	taskService := service.NewTaskService(fileStore, executor)

	var eventWG sync.WaitGroup
	eventWG.Add(1)
	go func() {
		defer eventWG.Done()
		for event := range executor.Events() {
			if err := taskService.HandleEvent(event); err != nil {
				fmt.Fprintf(os.Stderr, "handle event error: %v\n", err)
			}
		}
	}()
	defer func() {
		executor.Stop()
		eventWG.Wait()
	}()

	if len(os.Args) == 1 {
		usage()
		return
	}

	command := os.Args[1]
	args := os.Args[2:]

	var err error

	switch command {
	case "add":
		err = addTask(taskService, args)
	case "list":
		err = listTasks(taskService)
	case "get":
		err = getTask(taskService, args)
	case "update":
		err = updateTask(taskService, args)
	case "delete":
		err = deleteTask(taskService, args)
	case "run":
		err = runTask(taskService, args)
	case "retry":
		err = retryTask(taskService, args)
	case "help":
		usage()
		return
	default:
		err = fmt.Errorf("unknown command %q", command)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
		usage()
		os.Exit(1)
	}
}

func addTask(taskService *service.Service, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("add command requires a title")
	}

	title := args[0]
	command := ""
	if len(args) > 1 {
		command = strings.TrimSpace(strings.Join(args[1:], " "))
	}

	t, err := taskService.AddTask(title, command)
	if err != nil {
		return err
	}

	fmt.Printf("added task %d\n", t.ID)
	printTask(t)
	return nil
}

func listTasks(taskService *service.Service) error {
	tasks, err := taskService.ListTasks()
	if err != nil {
		return err
	}

	if len(tasks) == 0 {
		fmt.Println("no tasks found")
		return nil
	}

	for _, t := range tasks {
		printTask(t)
	}

	return nil
}

func getTask(taskService *service.Service, args []string) error {
	id, err := parseID(args)
	if err != nil {
		return err
	}

	t, err := taskService.GetTask(id)
	if err != nil {
		return err
	}

	printTask(t)
	return nil
}

func updateTask(taskService *service.Service, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("update command requires a task id and at least one update field")
	}

	id, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid task id: %q", args[0])
	}

	updates := args[1:]
	title := ""
	status := ""
	command := ""

	// Allow `update <id> ready` to reset a task without forcing a title.
	if updates[0] == task.StatusReady {
		status = task.StatusReady
		if len(updates) > 1 {
			command = strings.TrimSpace(strings.Join(updates[1:], " "))
		}
	} else {
		title = updates[0]
		if len(updates) > 1 {
			if updates[1] == task.StatusReady {
				status = task.StatusReady
				if len(updates) > 2 {
					command = strings.TrimSpace(strings.Join(updates[2:], " "))
				}
			} else {
				command = strings.TrimSpace(strings.Join(updates[1:], " "))
			}
		}
	}

	t, err := taskService.UpdateTask(id, title, status, command)
	if err != nil {
		return err
	}

	fmt.Printf("updated task %d\n", t.ID)
	printTask(t)
	return nil
}

func deleteTask(taskService *service.Service, args []string) error {
	id, err := parseID(args)
	if err != nil {
		return err
	}

	if err := taskService.DeleteTask(id); err != nil {
		return err
	}

	fmt.Printf("deleted task %d\n", id)
	return nil
}

func runTask(taskService *service.Service, args []string) error {
	id, err := parseID(args)
	if err != nil {
		return err
	}

	t, err := taskService.RunTask(id)
	if err != nil {
		return err
	}

	fmt.Printf("queued task %d\n", t.ID)
	printTask(t)
	return nil
}

func retryTask(taskService *service.Service, args []string) error {
	id, err := parseID(args)
	if err != nil {
		return err
	}

	t, err := taskService.RetryTask(id)
	if err != nil {
		return err
	}

	fmt.Printf("retry queued for task %d\n", t.ID)
	printTask(t)
	return nil
}

func parseID(args []string) (int, error) {
	if len(args) != 1 {
		return 0, fmt.Errorf("missing task id")
	}

	id, err := strconv.Atoi(args[0])
	if err != nil {
		return 0, fmt.Errorf("invalid task id: %q", args[0])
	}

	return id, nil
}

func usage() {
	fmt.Println("Usage:")
	fmt.Println("  go run . list")
	fmt.Println("  go run . add <title> <command>")
	fmt.Println("  go run . get <task id>")
	fmt.Println("  go run . update <task id> <title> [ready] [command]")
	fmt.Println("  go run . update <task id> ready [command]")
	fmt.Println("  go run . delete <task id>")
	fmt.Println("  go run . run <task id>")
	fmt.Println("  go run . retry <task id>")
}

func printTask(current task.Task) {
	task.ApplyRetryDefaults(&current)

	fmt.Printf("%d. [%s] %s\n", current.ID, current.Status, current.Title)
	fmt.Printf("command=%s\n", current.Command)

	if current.Attempts > 0 || current.Status == task.StatusRetry || current.Status == task.StatusFailed {
		fmt.Printf("attempts=%d/%d\n", current.Attempts, current.MaxAttempts)
	}

	if current.Output != "" {
		fmt.Printf("output=%s\n", current.Output)
	}

	if current.ErrorMsg != "" {
		fmt.Printf("error=%s\n", current.ErrorMsg)
	}

	fmt.Println()
}
