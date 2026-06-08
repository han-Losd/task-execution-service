package runtime

import "testing"

func TestAcquireServeLockRejectsSecondInstance(t *testing.T) {
	lockPath := t.TempDir() + "/serve.lock"

	lock, err := acquireServeLock(lockPath)
	if err != nil {
		t.Fatalf("acquireServeLock() error = %v", err)
	}
	defer func() {
		if err := lock.Release(); err != nil {
			t.Fatalf("Release() error = %v", err)
		}
	}()

	secondLock, err := acquireServeLock(lockPath)
	if err == nil {
		_ = secondLock.Release()
		t.Fatal("acquireServeLock() second call succeeded, want conflict")
	}
}

func TestAcquireServeLockCanBeReacquiredAfterRelease(t *testing.T) {
	lockPath := t.TempDir() + "/serve.lock"

	lock, err := acquireServeLock(lockPath)
	if err != nil {
		t.Fatalf("acquireServeLock() error = %v", err)
	}

	if err := lock.Release(); err != nil {
		t.Fatalf("Release() error = %v", err)
	}

	secondLock, err := acquireServeLock(lockPath)
	if err != nil {
		t.Fatalf("acquireServeLock() after release error = %v", err)
	}

	if err := secondLock.Release(); err != nil {
		t.Fatalf("Release() second lock error = %v", err)
	}
}
