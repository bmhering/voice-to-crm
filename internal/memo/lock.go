package memo

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var errLocked = errors.New("the lock is taken")

// LockDir takes the exclusive lock of a data directory, so that only one
// program works on its memos. The operating system releases the lock when the
// program ends, also after a crash. The caller must keep the result reachable:
// the garbage collector closes an unused file, which releases the lock.
func LockDir(dir string) (io.Closer, error) {
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("lock data directory: %w", err)
	}
	if err := lockFile(f); err != nil {
		f.Close()
		if errors.Is(err, errLocked) {
			return nil, fmt.Errorf("data directory %q is in use by another running program, stop it or set another DATA_DIR", dir)
		}
		return nil, fmt.Errorf("lock data directory: %w", err)
	}
	return f, nil
}
