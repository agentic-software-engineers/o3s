package jobcall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
)

// errEndedEarly marks a host that closed the call before its end.
var errEndedEarly = errors.New("the host ended the call before the job's end")

// Call asks the host on the connection for the job, the bundle of the ask's size following the ask, and waits for the
// job's end. It writes the job's log to the writer as it comes, and each file the job hands back into the root at its
// path. It hands back the job's exit code, with the failure that ended the call where one did.
func Call(ctx context.Context, c net.Conn, a Ask, bundle io.Reader, log io.Writer, root *os.Root) (int, error) {
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	go func() {
		// Send the ask, then the bundle, which the host reads up to the ask's size
		if err := json.NewEncoder(c).Encode(a); err == nil {
			_, _ = io.CopyN(c, bundle, a.Size)
		}
	}()
	dec := json.NewDecoder(c)
	var written error
	// Take each frame until the call's end
	for {
		var f frame
		// Name a host that ends the call early, or a context that ended it
		if err := dec.Decode(&f); err != nil {
			return 1, errors.Join(written, ctx.Err(), fmt.Errorf("%w: %w", errEndedEarly, err))
		}
		// Take each kind of frame in its own way
		switch {
		case f.Exit != nil:
			return ended(*f.Exit, f.Error, written)
		case f.Return != nil:
			written = errors.Join(written, place(root, *f.Return))
		default:
			_, _ = io.WriteString(log, f.Log)
		}
	}
}

// ended hands back the job's exit code with the host's failure and any file that stayed unwritten, a failure turning
// a code of zero into one.
func ended(code int, hostErr string, written error) (int, error) {
	err := written
	// Name the host's failure in its words
	if hostErr != "" {
		err = errors.Join(errors.New(hostErr), written)
	}
	// Report a call that failed with a failing code
	if err != nil && code == 0 {
		code = 1
	}
	return code, err
}

// place writes a file the job hands back into the root at its path, making the folders it lies in, and turns away a
// path that leaves the root.
func place(root *os.Root, f file) error {
	// Make the folders the file lies in
	if dir := path.Dir(f.Path); dir != "." {
		// Hand back a folder that stays unmade or lies outside the root
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("write %s: %w", f.Path, err)
		}
	}
	// Hand back a file that stays unwritten or lies outside the root
	if err := root.WriteFile(f.Path, f.Data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", f.Path, err)
	}
	return nil
}
