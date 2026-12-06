package course

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrBusy is returned by Run while another check runs, in this or another
// dockerlings process (the web UI, the TUI, an assistant's CLI). Checks share
// container names and ports: a second one would fail on them, or its cleanup
// would remove the first one's containers.
var ErrBusy = errors.New("another check is running")

// lockFile sits in the exercises directory, beside checker_lib.sh.
const lockFile = ".check.lock"

// lockChecks takes the check lock in dir, the directory holding the exercise
// directories. The lock holds the owner's PID, so a lock left behind by a
// process that crashed is taken over.
func lockChecks(dir string) (unlock func(), err error) {
	path := filepath.Join(dir, lockFile)
	for range 2 {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_, werr := fmt.Fprintf(f, "%d\n", os.Getpid())
			if cerr := f.Close(); werr == nil {
				werr = cerr
			}
			if werr != nil {
				os.Remove(path)
				return nil, fmt.Errorf("could not take the check lock: %w", werr)
			}
			return func() { os.Remove(path) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("could not take the check lock: %w", err)
		}
		if owner, busy := lockOwner(path); busy {
			return nil, fmt.Errorf("%w (dockerlings process %d)", ErrBusy, owner)
		}
		os.Remove(path) // left by a process that is gone
	}
	return nil, ErrBusy
}

// lockOwner reports who holds the lock at path, and whether they still run.
func lockOwner(path string) (pid int, busy bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	pid, err = strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		// No PID yet: its owner may be between creating and writing it.
		info, serr := os.Stat(path)
		return 0, serr == nil && time.Since(info.ModTime()) < 5*time.Second
	}
	return pid, processAlive(pid)
}
