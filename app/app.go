package app

import (
	"todo/service"
	"todo/task"
)

type taskService interface {
	AddTask(title, command string) (task.Task, error)
	GetTask(id int) (task.Task, error)
	ListTasks() ([]task.Task, error)
	UpdateTask(id int, title, status, command string) (task.Task, error)
	DeleteTask(id int) error
	RunTask(id int) (task.Task, error)
	DispatchPendingTask(id int) (task.Task, service.DispatchResult, error)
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

func (a *App) GetTask(id int) (task.Task, error) {
	return a.service.GetTask(id)
}

func (a *App) UpdateTask(id int, title, status, command string) (task.Task, error) {
	return a.service.UpdateTask(id, title, status, command)
}

func (a *App) DeleteTask(id int) error {
	return a.service.DeleteTask(id)
}

func (a *App) RunTask(id int) (task.Task, error) {
	if _, err := a.service.RunTask(id); err != nil {
		return task.Task{}, err
	}

	dispatchedTask, _, err := a.service.DispatchPendingTask(id)
	if err != nil {
		return task.Task{}, err
	}

	return dispatchedTask, nil
}
