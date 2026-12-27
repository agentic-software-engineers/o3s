package providers

// The bounds of what the cache reads from a registry, which a test lowers.
var (
	MaxPackage  = &maxPackage
	MaxDocument = &maxDocument
)

// The window the cache keeps an unused entry for, and the file that dates its last prune.
const (
	KeepFor = keepFor
	Marker  = pruneMarker
)
