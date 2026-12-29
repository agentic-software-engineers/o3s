// Package hostd keeps one o3s host process running for each home: it holds the home for one process, places its
// sockets and log, serves its control socket, and has the user's service manager start it whenever it has gone.
package hostd

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// ErrHeld reports a home another host process holds already.
var ErrHeld = errors.New("another host process holds this home")

// Lock is the hold one host process keeps on its home for as long as it runs.
type Lock struct {
	f *os.File
}

// TryLock takes the hold on the lock file at once for the process with the pid, and reports ErrHeld while another
// process keeps it. It names the holder before it hands the hold back, so a held file always names its holder, never
// one that crashed before it.
func TryLock(path string, pid int) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	// Hand back a lock file that fails to open
	if err != nil {
		return nil, err
	}
	// Close the file again when the hold is refused
	if err := tryLock(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	l := &Lock{f: f}
	// Let go of a hold that fails to name its holder
	if err := l.name(pid); err != nil {
		return nil, errors.Join(err, l.Release())
	}
	return l, nil
}

// nameAt is where the lock file names its holder, past the first byte, which the hold covers on systems whose locks
// keep other processes from reading what they cover.
const nameAt = 1

// nameRoom bounds the holder's name, a pid in decimal.
const nameRoom = 20

// name records the pid of the process that holds the home in the lock file, over any name before it, so a stop finds
// the process to end where it stays silent.
func (l *Lock) name(pid int) error {
	// Hand back a name that fails to clear
	if err := l.f.Truncate(nameAt); err != nil {
		return err
	}
	_, err := l.f.WriteAt([]byte(strconv.Itoa(pid)), nameAt)
	return err
}

// Holder is the pid the holder of the lock file at the path named, and 0 where none named itself. It reads past the
// byte the hold covers, so it reads while another process holds the home.
func Holder(path string) int {
	f, err := os.Open(path)
	// Name no holder where the file stays shut
	if err != nil {
		return 0
	}
	defer f.Close()
	buf := make([]byte, nameRoom)
	n, _ := f.ReadAt(buf, nameAt)
	pid, err := strconv.Atoi(strings.TrimSpace(string(buf[:n])))
	// Name no holder where the file names none
	if err != nil {
		return 0
	}
	return pid
}

// Release clears the holder's name and lets go of the hold.
func (l *Lock) Release() error {
	_ = l.f.Truncate(0)
	_ = unlock(l.f)
	return l.f.Close()
}
