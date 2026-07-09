package app

import (
	"todo/task"
)

type taskService interface {
	AddTask(title, command string) (task.Task, error)
	CreateTasksExport(title string, autoSubmit bool) (task.Task, error)
	GetTask(id int) (task.Task, error)
	ListTasks() ([]task.Task, error)
	UpdateTask(id int, title, status, command string) (task.Task, error)
	DeleteTask(id int) error
	SubmitTask(id int) (task.Task, error)
}

type App struct {
	service taskService
}

func New(taskService taskService) *App {
	return &App{service: taskService}
}

func (a *App) ListTasks() ([]task.Task, error) {
	return a.service.ListTasks()
}

func (a *App) AddTask(title, command string) (task.Task, error) {
	return a.service.AddTask(title, command)
}

func (a *App) CreateTasksExport(title string, autoSubmit bool) (task.Task, error) {
	return a.service.CreateTasksExport(title, autoSubmit)
}

func (a *App) GetTask(id int) (task.Task, error) {
	return a.service.GetTask(id)
}

func (a *App) UpdateTask(id int, title, status, command string) (task.Task, error) {
	return a.service.UpdateTask(id, title, status, command)
}

func (a *App) DeleteTask(id int) error {
	return a.service.DeleteTask(id)
}

func (a *App) SubmitTask(id int) (task.Task, error) {
	return a.service.SubmitTask(id)
}
