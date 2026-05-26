package main

import "testing"

func TestAcquireServeLockRejectsSecondInstance(t *testing.T) {
	// 验证同一把服务锁不能被两个 runtime 实例同时拿到。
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
	// 验证锁在显式释放后可以被后续实例重新获取。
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
