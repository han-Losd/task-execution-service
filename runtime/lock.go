package runtime

import (
	"fmt"
	"os"
	"path/filepath"
)

type serveLock struct {
	path string
}

func acquireServeLock(path string) (*serveLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("create serve lock dir: %w", err)
	}

	lockFile, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("serve already running: lock file exists at %s", path)
		}
		return nil, fmt.Errorf("create serve lock: %w", err)
	}

	if _, err := fmt.Fprintf(lockFile, "%d\n", os.Getpid()); err != nil {
		_ = lockFile.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("write serve lock: %w", err)
	}

	if err := lockFile.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("close serve lock: %w", err)
	}

	return &serveLock{path: path}, nil
}

func (l *serveLock) Release() error {
	if l == nil || l.path == "" {
		return nil
	}

	if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
		return err
	}

	return nil
}
