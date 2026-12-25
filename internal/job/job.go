// Package job runs a home's host jobs: each phase of a job in a fresh container of its own, made from the pinned cage
// image with only the job's features, bounded by the job's limits, on a checkout of the approved commit, reaching only
// the job's hosts through a proxy and DNS of its own, with keys and decryption kept on the host.
package job

import (
	"context"
	"io"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// Source is the approved commit a job checks out, in a read-only copy of the repository on the host. NewSource alone
// makes one, from the commit origin serves for the job.
type Source struct {
	repo   string
	commit string
}

// Repo is the folder of the read-only copy of the repository on the host.
func (s Source) Repo() string {
	return s.repo
}

// Commit is the full hash of the approved commit.
func (s Source) Commit() string {
	return s.commit
}

// Origin is the remote a repository's commits are pushed to, with the credential the host presents to it.
type Origin struct {
	// URL is the origin's https:// address.
	URL string
	// Credential is what the host presents to the origin, and nothing where it is empty.
	Credential *Credential
}

// Credential is what a host presents for a repository over HTTPS, kept on the host.
type Credential struct {
	// Username names the account, any name where the host reads the token alone.
	Username string
	// Password is the account's password or token.
	Password string
}

// Repos reads the read-only copies of repositories on the host and the refs of their origins, with no git on the host.
type Repos interface {
	// Files hands back the files of the source's commit whose paths match the glob, * within one segment and ** across
	// segments, by their slash-separated paths.
	Files(ctx context.Context, src Source, glob string) (map[string][]byte, error)
	// Archive writes the tree of the source's commit as a tar stream, every path below the prefix given.
	Archive(ctx context.Context, src Source, prefix string, w io.Writer) error
	// Holds reports a commit the read-only copy in the folder lacks.
	Holds(ctx context.Context, repo, commit string) error
	// Unbundle stores the objects of a git bundle in the read-only copy in the folder, making it where it is missing,
	// and hands back the commit each of the bundle's refs names.
	Unbundle(ctx context.Context, repo string, bundle io.Reader) (map[string]string, error)
	// RemoteRefs lists the refs a remote repository serves over HTTPS, with the commit each names, presenting the
	// credential where one is given.
	RemoteRefs(ctx context.Context, url string, cred *Credential) (map[string]string, error)
}

// Image is what a job's image is made from: the files of the folder the devcontainer CLI builds, and the tag the
// image takes, a hash of every input.
type Image struct {
	// Tag names the image, a hash of everything it is made from, so an image with the tag is the one these files make.
	Tag string
	// Files are the files of the folder the image is built from, by their slash-separated paths in it.
	Files map[string][]byte
}

// Transport is the Docker a home's jobs run on, the host's own for a home on the host and the VM's for a home in a VM,
// with the way the job's containers reach the host's proxy and DNS for them.
type Transport interface {
	// Docker runs the docker CLI with the arguments and streams given on that Docker, and hands back its failure.
	Docker(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error
	// Build builds the image from its files with the devcontainer CLI on that Docker, its log going to the writer.
	Build(ctx context.Context, image Image, log io.Writer) error
	// Listen offers the proxy and DNS to a job's container as the sockets proxy.sock and dns.sock in one folder on
	// that Docker's side, and hands back the folder with what stops offering them. Each connection goes to its handler.
	Listen(ctx context.Context, proxy, dns relay.Handler) (string, func() error, error)
	// Share offers a folder of the host read-only on that Docker's side, and hands back where it lies there.
	Share(ctx context.Context, dir string) (string, error)
}

// Where a job's container finds its providers.
const (
	// ProvidersDir is where the runner mounts the mirror's folder read-only in a job's container.
	ProvidersDir = "/opt/o3s/providers"
	// ProvidersConfig is the CLI config file inside the mirror's folder, which the runner names in TF_CLI_CONFIG_FILE.
	ProvidersConfig = "tofurc"
)

// Providers readies the providers a job's checkout names, from a cache on the host that holds each verified against
// the checksums of the checkout's lock files.
type Providers interface {
	// Mirror readies the providers the lock file of the job's folder in the source names, fetched from the job's own
	// hosts alone, and hands back the folder on the transport's Docker that holds them as a read-only mirror, with the
	// CLI config file ProvidersConfig that points the tools at it, and empty where the folder names none.
	Mirror(ctx context.Context, src Source, j config.Job) (string, error)
}

// Decrypter decrypts an encrypted file of the checkout on the host with a key that stays there.
type Decrypter interface {
	// Decrypt decrypts the file with the key the name gives, and hands back its values by their names. The file's name
	// is its path in the checkout, whose extension names its format.
	Decrypt(ctx context.Context, key string, name string, file []byte) (map[string]string, error)
}

// Plan is a plan a job's plan steps wrote, kept on the host between the job's two containers, tied to the commit it ran
// on and the policy it ran under.
type Plan struct {
	// Source is the commit the plan ran on, which the apply checks out.
	Source Source
	// Policy is the hash of the job's policy the plan ran under, as sha256:<hex>, which the apply checks again.
	Policy string
	// Path is where the plan file lies on the host.
	Path string
	// Hash is the plan file's hash, as sha256:<hex>, which the user approves and the apply checks again.
	Hash string
}

// Return is a file a job hands back to the cage, by its path in the checkout.
type Return struct {
	// Path is where the file lies in the checkout, slash-separated.
	Path string
	// Data is the file's content.
	Data []byte
}
