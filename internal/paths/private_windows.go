package paths

import "os"

// Private makes a folder for its owner, below the user's profile whose access list already keeps it to that user.
func Private(dir string) error {
	return os.MkdirAll(dir, 0o700)
}
