package access

// Forward is one thing this machine hands the running cage, how it hands it, and by what way.
type Forward struct {
	What string `json:"what"`
	// Mode is how the cage holds it: read-only or read-write for a mount, and refused or kept out for the editor.
	Mode string `json:"mode"`
	// Via is the way it reaches the cage: the engine's mounts, or the editor's connection.
	Via string `json:"via"`
}
