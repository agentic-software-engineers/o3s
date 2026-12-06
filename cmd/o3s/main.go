// Command o3s sets up the hosts, secrets and features of an o3s home.
package main

import (
	"context"
	"os"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// version is the version a release build sets.
var version string

// The digests of the images a release build was built with, which the release sets.
var (
	bridgeDigest string
	cageDigest   string
	nriDigest    string
)

func main() {
	cli.Version = version
	cli.Digests = map[string]string{release.BridgeImage: bridgeDigest, release.CageImage: cageDigest, release.NRIImage: nriDigest}
	os.Exit(cli.Run(context.Background(), os.Args[1:], cli.Streams{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}))
}
