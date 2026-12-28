// Command hash prints the content hash of one image the workflows build, from the exact inputs that go into it, read
// from the repository in the working directory, or with -ref the reference the image goes by in the store.
//
// Usage:
//
//	go run ./images/hash [-ref] <image> <arch>
//
// The image is a folder under images/ that holds a Dockerfile, or vm for the base image a home's VM boots from, and
// the arch is amd64 or arm64.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/agentic-software-engineers/o3s/images"
)

func main() {
	ref := flag.Bool("ref", false, "print the reference the image goes by in the store")
	flag.Parse()
	// Name the usage when the arguments differ from an image and an architecture
	if flag.NArg() != 2 {
		fmt.Fprintln(os.Stderr, "usage: hash [-ref] <image> <arch>")
		os.Exit(2)
	}
	show := images.Hash
	// Print the image's reference in the store where the flag asks for it
	if *ref {
		show = images.Ref
	}
	out, err := show(".", flag.Arg(0), flag.Arg(1))
	// Stop with the reason an image fails to hash
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(out)
}
