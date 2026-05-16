package runner

import (
	"os/exec"
	"strings"
)

func Run(command string) (string, error) {
	out, err := exec.Command("bash", "-lc", command).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
