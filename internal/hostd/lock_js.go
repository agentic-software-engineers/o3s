package hostd

import "os"

// tryLock takes the hold on the file, which the one page that runs o3s keeps alone.
func tryLock(*os.File) error { return nil }

// unlock lets go of the hold on the file.
func unlock(*os.File) error { return nil }
