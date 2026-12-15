package paths

import "errors"

// ErrNotPrivate names a path o3s leaves as it is rather than keep for its owner: a link, another kind of file, or a
// folder of another user.
var ErrNotPrivate = errors.New("folder belongs to someone else or is a link")
