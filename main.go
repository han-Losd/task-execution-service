package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"todo/client"
	todoruntime "todo/runtime"
	"todo/task"
)

func main() {
	if len(os.Args) == 1 {
		usage()
		return
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	applyConfig(cfg)
	apiClient := newAPIClient(cfg)
	command := os.Args[1]
	args := os.Args[2:]

	err = nil

	switch command {
	case "serve":
		err = todoruntime.RunServe(context.Background(), runtimeConfig(cfg))
	case "add":
		err = addTask(apiClient, args)
	case "export-tasks":
		err = exportTasks(apiClient, args)
	case "list":
		err = listTasks(apiClient)
	case "get":
		err = getTask(apiClient, args)
	case "update":
		err = updateTask(apiClient, args)
	case "delete":
		err = deleteTask(apiClient, args)
	case "submit":
		err = submitTask(apiClient, args)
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

func addTask(apiClient *client.Client, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("add command requires a title")
	}

	title := args[0]
	command := ""
	if len(args) > 1 {
		command = strings.TrimSpace(strings.Join(args[1:], " "))
	}

	t, err := apiClient.AddTask(title, command)
	if err != nil {
		return err
	}

	fmt.Printf("added task %d\n", t.ID)
	printTask(t)
	return nil
}

func listTasks(apiClient *client.Client) error {
	tasks, err := apiClient.ListTasks()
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

func exportTasks(apiClient *client.Client, args []string) error {
	autoSubmit := false
	filtered := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "--submit" || arg == "--auto-submit" {
			autoSubmit = true
			continue
		}
		filtered = append(filtered, arg)
	}

	title := "export task report"
	if len(filtered) > 0 {
		title = strings.TrimSpace(strings.Join(filtered, " "))
	}

	t, err := apiClient.CreateTasksExport(title, autoSubmit)
	if err != nil {
		return err
	}

	fmt.Printf("created export task %d\n", t.ID)
	printTask(t)
	return nil
}

func getTask(apiClient *client.Client, args []string) error {
	id, err := parseID(args)
	if err != nil {
		return err
	}

	t, err := apiClient.GetTask(id)
	if err != nil {
		return err
	}

	printTask(t)
	return nil
}

func updateTask(apiClient *client.Client, args []string) error {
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

	// 允许使用 `update <id> ready` 直接重置任务，而不必强制更新标题。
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

	t, err := apiClient.UpdateTask(id, title, status, command)
	if err != nil {
		return err
	}

	fmt.Printf("updated task %d\n", t.ID)
	printTask(t)
	return nil
}

func deleteTask(apiClient *client.Client, args []string) error {
	id, err := parseID(args)
	if err != nil {
		return err
	}

	if err := apiClient.DeleteTask(id); err != nil {
		return err
	}

	fmt.Printf("deleted task %d\n", id)
	return nil
}

func submitTask(apiClient *client.Client, args []string) error {
	id, err := parseID(args)
	if err != nil {
		return err
	}

	t, err := apiClient.SubmitTask(id)
	if err != nil {
		return err
	}

	fmt.Printf("submitted task %d\n", t.ID)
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
	fmt.Println("  go run . serve")
	fmt.Println("  go run . list")
	fmt.Println("  go run . add <title> <command>")
	fmt.Println("  go run . export-tasks [title] [--submit]")
	fmt.Println("  go run . get <task id>")
	fmt.Println("  go run . update <task id> <title> [ready] [command]")
	fmt.Println("  go run . update <task id> ready [command]")
	fmt.Println("  go run . delete <task id>")
	fmt.Println("  go run . submit <task id>")
}

func newAPIClient(cfg Config) *client.Client {
	return client.NewWithHTTPClient(controlBaseURL(cfg), newHTTPClient(cfg))
}

func runtimeConfig(cfg Config) todoruntime.Config {
	return todoruntime.Config{
		StoreBackend:                cfg.StoreBackend,
		ServerAddr:                  cfg.ServerAddr,
		TasksFilePath:               cfg.TasksFilePath,
		ServeLockFilePath:           cfg.ServeLockFilePath,
		MySQLDriver:                 cfg.MySQLDriver,
		MySQLDSN:                    cfg.MySQLDSN,
		ExportsDir:                  cfg.ExportsDir,
		WorkerCount:                 cfg.WorkerCount,
		QueueSize:                   cfg.QueueSize,
		TaskTimeout:                 cfg.TaskTimeout,
		PendingDispatchPollInterval: cfg.PendingDispatchPollInterval,
		PendingDispatchTimeout:      cfg.PendingDispatchTimeout,
		ShutdownTimeout:             cfg.ShutdownTimeout,
	}
}

func printTask(current task.Task) {
	task.ApplyRetryDefaults(&current)

	fmt.Printf("%d. [%s] %s\n", current.ID, current.Status, current.Title)
	fmt.Printf("type=%s\n", current.Type)
	fmt.Printf("command=%s\n", current.Command)

	if current.Attempts > 0 || current.Status == task.StatusFailed {
		fmt.Printf("attempts=%d/%d\n", current.Attempts, current.MaxAttempts)
	}

	if current.Output != "" {
		fmt.Printf("output=%s\n", current.Output)
	}

	if current.ErrorMsg != "" {
		fmt.Printf("error=%s\n", current.ErrorMsg)
	}

	if current.ResultPath != "" {
		fmt.Printf("result_path=%s\n", current.ResultPath)
	}

	fmt.Println()
}
