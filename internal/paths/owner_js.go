package paths

import "os"

// ownedByUser reports every file of the page's fs as the user's own, since the page's files belong to its origin alone,
// whichever user the fs names.
func ownedByUser(os.FileInfo) bool {
	return true
}
