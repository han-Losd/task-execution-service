package runner

type Runner interface {
	RunCommand(command string) (string, error)
}
