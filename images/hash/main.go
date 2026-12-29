// Command hash prints the content hash of one image the workflows build, from the exact inputs that go into it, read
// from the repository in the working directory.
//
// Usage:
//
//	go run ./images/hash <image> <arch>
//
// The image is a folder under images/ that holds a Dockerfile, or vm for the base image a home's VM boots from, and
// the arch is amd64 or arm64.
package main

import (
	"fmt"
	"os"

	"github.com/agentic-software-engineers/o3s/images"
)

func main() {
	// Name the usage when the arguments differ from an image and an architecture
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: hash <image> <arch>")
		os.Exit(2)
	}
	sum, err := images.Hash(".", os.Args[1], os.Args[2])
	// Stop with the reason an image fails to hash
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(sum)
}
