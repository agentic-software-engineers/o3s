// Package rotate keeps the logs o3s appends to within a limit, each moving aside to one older file once full.
package rotate

import (
	"os"
	"sync"
)

// File is a log that moves aside to one older file once it reaches its limit, and starts afresh.
type File struct {
	path  string
	limit int64

	mu   sync.Mutex
	f    *os.File
	size int64
}

// Open opens the log at the path for appending, to move aside at the limit in bytes.
func Open(path string, limit int64) (*File, error) {
	r := &File{path: path, limit: limit}
	// Hand back a log that fails to open
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

// Deferred is a log at the path that opens on its first write, so a log nothing writes to stays absent, to move aside
// at the limit in bytes.
func Deferred(path string, limit int64) *File {
	return &File{path: path, limit: limit}
}

// open opens the log for appending and notes how much it holds.
func (r *File) open() error {
	f, err := os.OpenFile(r.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	// Hand back a log that fails to open
	if err != nil {
		return err
	}
	info, err := f.Stat()
	// Hand back a log whose size stays unknown
	if err != nil {
		_ = f.Close()
		return err
	}
	r.f, r.size = f, info.Size()
	return nil
}

// Write appends the bytes, moving the log aside first when they would take it past its limit.
func (r *File) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Open a deferred log on its first write
	if r.f == nil {
		// Hand back a log that fails to open
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	// Move the full log aside before it passes its limit
	if r.size > 0 && r.size+int64(len(p)) > r.limit {
		// Hand back a log that fails to move aside
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// rotate closes the log, puts it in place of the older file, and opens a fresh one.
func (r *File) rotate() error {
	_ = r.f.Close()
	// Hand back a log that fails to move aside
	if err := os.Rename(r.path, r.path+".1"); err != nil {
		return err
	}
	return r.open()
}

// Close closes the log.
func (r *File) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Leave a deferred log that stayed shut as it is
	if r.f == nil {
		return nil
	}
	return r.f.Close()
}
