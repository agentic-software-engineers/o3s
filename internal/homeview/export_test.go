package homeview

import (
	"io"
	"io/fs"
)

// WriteFiles writes the view of the files of a home as a file system holds them, beside the certificate's content.
func WriteFiles(w io.Writer, files fs.FS, crt []byte) error {
	return write(w, files, crt)
}
