```go
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"todo/service"
	"todo/store"
)

const dataFile = "data/tasks.json"

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fileStore := store.NewFileStore(dataFile)
	executor := service.NewExecutor(3, 10)
	executor.Start(ctx)
	defer executor.Stop()

	taskService := service.NewTaskService(fileStore, executor)

	go func() {
		for result := range executor.Results() {
			if err := taskService.HandleResult(result); err != nil {
				fmt.Fprintf(os.Stderr, "handle result error: %v\n", err)
			}
		}
	}()

	if len(os.Args) < 2 {
		printUsage()
		return
	}

	command := os.Args[1]
	args := os.Args[2:]

	var err error

	switch command {
	case "list":
		err = listTasks(taskService)
	case "add":
		err = addTask(taskService, args)
	case "run":
		err = runTask(taskService, args)
	case "delete":
		err = deleteTask(taskService, args)
	default:
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	// 给异步结果一点时间落盘
	time.Sleep(500 * time.Millisecond)
}

func listTasks(taskService *service.TaskService) error {
	tasks, err := taskService.ListTasks()
	if err != nil {
		return err
	}

	if len(tasks) == 0 {
		fmt.Println("No tasks yet.")
		return nil
	}

	for _, task := range tasks {
		fmt.Printf("%d. [%s] %s | command=%s | output=%s\n",
			task.ID, task.Status, task.Title, task.Command, task.Output)
	}

	return nil
}

func addTask(taskService *service.TaskService, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: go run . add <title> <command>")
	}

	title := strings.TrimSpace(args[0])
	command := strings.TrimSpace(strings.Join(args[1:], " "))
	return taskService.AddTask(title, command)
}

func runTask(taskService *service.TaskService, args []string) error {
	id, err := parseID(args)
	if err != nil {
		return err
	}
	return taskService.ExecuteTask(id)
}

func deleteTask(taskService *service.TaskService, args []string) error {
	id, err := parseID(args)
	if err != nil {
		return err
	}
	return taskService.DeleteTask(id)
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

func printUsage() {
	fmt.Println("Usage:")
	fmt.Println("  go run . list")
	fmt.Println("  go run . add <title> <command>")
	fmt.Println("  go run . run <task id>")
	fmt.Println("  go run . delete <task id>")
}

```

