// Command holder stands in for an installed o3s: it names a version when asked, and otherwise runs until its input
// closes, holding its own file the way a running host process does.
package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	// Name a version where the installer asks for one
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("o3s version held")
		return
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}
