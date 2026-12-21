package secrets

import (
	"bytes"
	"io/fs"
	"path/filepath"
	"sync"
)

// memory keeps every secrets file of the page by its path, apart from the files the browser stores, so the values
// last only as long as the page.
var memory = struct {
	sync.Mutex
	files map[string][]byte
}{files: map[string][]byte{}}

// read hands back the secrets file the page keeps in memory.
func read(path string) ([]byte, error) {
	memory.Lock()
	defer memory.Unlock()
	data, ok := memory.files[filepath.Clean(path)]
	// Name a file the page has yet to keep
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	}
	return bytes.Clone(data), nil
}

// write keeps the secrets file in the page's memory.
func write(path string, data []byte) error {
	memory.Lock()
	defer memory.Unlock()
	memory.files[filepath.Clean(path)] = bytes.Clone(data)
	return nil
}
