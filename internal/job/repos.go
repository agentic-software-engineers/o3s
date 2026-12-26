package job

import (
	"archive/tar"
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

// The bounds of what the reader takes from the cage.
var (
	// maxFile is the largest file Files hands back.
	maxFile int64 = 1 << 20
	// maxCheckout is the largest sum of file sizes Archive writes, as a small pack of deltas can expand far past it.
	maxCheckout int64 = 4 << 30
)

var (
	// ErrTooLarge marks a bundle or a file larger than its bound.
	ErrTooLarge = errors.New("larger than its bound")
	// ErrBundle marks input that fails to read as a git bundle the copy can take.
	ErrBundle = errors.New("not a git bundle the copy can take")
	// ErrRemote marks a remote the reader keeps away from.
	ErrRemote = errors.New("remote out of the reader's reach")
)

// BundleTooLarge names a bundle past its bound in bytes.
func BundleTooLarge(bound int64) error {
	return fmt.Errorf("the bundle is %w of %d bytes", ErrTooLarge, bound)
}

// The first lines of the bundle formats the reader takes, as gitformat-bundle names them.
const (
	bundleV2 = "# v2 git bundle"
	bundleV3 = "# v3 git bundle"
)

// maxHeaderLine is the longest line of a bundle's header the reader takes.
const maxHeaderLine = 4096

// Git reads the read-only copies of repositories on the host in Go, so the host needs no git.
type Git struct {
	// HTTP reaches a remote, its every connection going through the home's proxy with the trust and credential the
	// caller gives it.
	HTTP *http.Client
}

// commit opens the copy in the folder and finds the commit in it.
func commit(dir, hash string) (*object.Commit, error) {
	repo, err := git.PlainOpen(dir)
	// Hand back a folder that holds no repository
	if err != nil {
		return nil, fmt.Errorf("open the copy in %s: %w", dir, err)
	}
	// Turn away a commit named other than by its full hash
	if !fullHash(hash) {
		return nil, fmt.Errorf("%w commit %q, want its full hash", config.ErrInvalid, hash)
	}
	c, err := repo.CommitObject(plumbing.NewHash(hash))
	// Name a commit the copy lacks
	if err != nil {
		return nil, fmt.Errorf("commit %s in %s: %w", hash, dir, err)
	}
	return c, nil
}

// Holds reports a commit the copy in the folder lacks.
func (Git) Holds(_ context.Context, repo, hash string) error {
	_, err := commit(repo, hash)
	return err
}

// Files hands back the files of the source's commit whose paths match the glob.
func (Git) Files(ctx context.Context, src Source, glob string) (map[string][]byte, error) {
	c, err := commit(src.repo, src.commit)
	// Hand back a commit that fails to read
	if err != nil {
		return nil, err
	}
	tree, err := c.Tree()
	// Hand back a tree that fails to read
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	err = tree.Files().ForEach(func(f *object.File) error {
		// Stop once the caller gives up
		if err := ctx.Err(); err != nil {
			return err
		}
		// Pass over a path the glob leaves out
		if !config.MatchPath(glob, f.Name) {
			return nil
		}
		// Turn away a file larger than its bound
		if f.Size > maxFile {
			return fmt.Errorf("%s is %w of %d bytes", f.Name, ErrTooLarge, maxFile)
		}
		data, err := readBlob(f)
		out[f.Name] = data
		return err
	})
	return out, err
}

// Archive writes the tree of the source's commit as a tar stream, every path below the prefix, each file with the
// commit's time.
func (Git) Archive(ctx context.Context, src Source, prefix string, w io.Writer) error {
	c, err := commit(src.repo, src.commit)
	// Hand back a commit that fails to read
	if err != nil {
		return err
	}
	tree, err := c.Tree()
	// Hand back a tree that fails to read
	if err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	var total int64
	err = tree.Files().ForEach(func(f *object.File) error {
		// Stop once the caller gives up
		if err := ctx.Err(); err != nil {
			return err
		}
		total += f.Size
		// Turn away a checkout whose files add up past its bound
		if total > maxCheckout {
			return fmt.Errorf("the checkout is %w of %d bytes", ErrTooLarge, maxCheckout)
		}
		h := &tar.Header{Name: prefix + f.Name, ModTime: c.Committer.When, Typeflag: tar.TypeReg, Mode: 0o644, Size: f.Size}
		// Write a link as a link to its target, which is small
		if f.Mode == filemode.Symlink {
			target, err := readBlob(f)
			// Hand back a link that fails to read
			if err != nil {
				return err
			}
			h.Typeflag, h.Linkname, h.Mode, h.Size = tar.TypeSymlink, string(target), 0o777, 0
			return tw.WriteHeader(h)
		}
		// Keep a program executable
		if f.Mode == filemode.Executable {
			h.Mode = 0o755
		}
		// Hand back an entry that stays unwritten
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		return streamBlob(f, tw)
	})
	return errors.Join(err, tw.Close())
}

// streamBlob copies a file of a tree to the writer as it reads it.
func streamBlob(f *object.File, w io.Writer) error {
	r, err := f.Reader()
	// Hand back a blob that fails to open
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.Copy(w, r)
	return err
}

// readBlob reads a file of a tree whole.
func readBlob(f *object.File) ([]byte, error) {
	r, err := f.Reader()
	// Hand back a blob that fails to open
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// bundleHeader is what a bundle's header names: the commits it needs the copy to hold, and its refs.
type bundleHeader struct {
	needs []plumbing.Hash
	refs  map[string]string
}

// Unbundle stores the objects of a git bundle of up to the bound in bytes in the copy in the folder, making the copy
// where it is missing, and hands back the commit each of the bundle's refs names. A copy it made goes again where the
// bundle fails.
func (Git) Unbundle(ctx context.Context, repo string, bundle io.Reader, bound int64) (map[string]string, error) {
	limited := &io.LimitedReader{R: bundle, N: bound + 1}
	br := bufio.NewReaderSize(limited, maxHeaderLine)
	h, err := readBundleHeader(br)
	// Hand back a header that fails to read
	if err != nil {
		return nil, err
	}
	r, made, err := openOrInit(repo)
	// Hand back a copy that fails to open
	if err != nil {
		return nil, err
	}
	err = store(ctx, r, h, br)
	// Turn away a bundle that ran past its bound
	if limited.N <= 0 {
		err = errors.Join(err, BundleTooLarge(bound))
	}
	// Take a copy made for the bundle away where the bundle fails
	if err != nil && made {
		err = errors.Join(err, os.RemoveAll(repo))
	}
	// Hand back a bundle that fails to land
	if err != nil {
		return nil, err
	}
	return h.refs, nil
}

// store checks that the copy holds the commits the bundle needs, stores the bundle's pack, and checks that the copy
// holds every commit the bundle's refs name.
func store(ctx context.Context, r *git.Repository, h bundleHeader, pack io.Reader) error {
	// Require every commit the bundle builds on
	for _, need := range h.needs {
		// Name a commit the copy lacks
		if _, err := r.CommitObject(need); err != nil {
			return fmt.Errorf("%w: it needs commit %s, which the copy lacks", ErrBundle, need)
		}
	}
	// Stop once the caller gives up
	if err := ctx.Err(); err != nil {
		return err
	}
	// Hand back a pack that fails to land
	if err := packfile.UpdateObjectStorage(r.Storer, pack); err != nil {
		return fmt.Errorf("%w: %w", ErrBundle, err)
	}
	// Require each ref's commit in the copy
	for name, hash := range h.refs {
		// Name a ref whose commit the pack left out
		if _, err := r.CommitObject(plumbing.NewHash(hash)); err != nil {
			return fmt.Errorf("%w: ref %s names commit %s, which the pack lacks", ErrBundle, name, hash)
		}
	}
	return nil
}

// openOrInit opens the copy in the folder, or makes a bare one where the folder is missing, and reports whether it made
// one.
func openOrInit(dir string) (*git.Repository, bool, error) {
	r, err := git.PlainOpen(dir)
	// Take a copy the folder holds
	if err == nil {
		return r, false, nil
	}
	// Hand back a folder that holds something other than a copy
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		return nil, false, fmt.Errorf("open the copy in %s: %w", dir, err)
	}
	r, err = git.PlainInit(dir, true)
	return r, err == nil, err
}

// readBundleHeader reads a bundle's header up to the blank line that ends it.
func readBundleHeader(br *bufio.Reader) (bundleHeader, error) {
	h := bundleHeader{refs: map[string]string{}}
	first, err := headerLine(br)
	// Turn away input that opens with another line
	if err != nil || first != bundleV2 && first != bundleV3 {
		return h, fmt.Errorf("%w: it opens with %q", ErrBundle, first)
	}
	// Read each line up to the blank one
	for {
		line, err := headerLine(br)
		// Turn away a header cut short
		if err != nil {
			return h, fmt.Errorf("%w: %w", ErrBundle, err)
		}
		// Take the line by its kind
		switch {
		case line == "":
			return h, nil
		case strings.HasPrefix(line, "@"):
			// Take the one object format the copy holds
			if line != "@object-format=sha1" && !strings.HasPrefix(line, "@filter=") {
				return h, fmt.Errorf("%w: capability %s", ErrBundle, line)
			}
		case strings.HasPrefix(line, "-"):
			hash, _, _ := strings.Cut(line[1:], " ")
			// Turn away a needed commit named other than by its full hash
			if !fullHash(hash) {
				return h, fmt.Errorf("%w: needs %q", ErrBundle, hash)
			}
			h.needs = append(h.needs, plumbing.NewHash(hash))
		default:
			hash, name, ok := strings.Cut(line, " ")
			// Turn away a ref without its full hash and its name
			if !ok || !fullHash(hash) || name == "" {
				return h, fmt.Errorf("%w: ref line %q", ErrBundle, line)
			}
			h.refs[name] = hash
		}
	}
}

// headerLine reads one line of a bundle's header without its line end, turning away a line too long for a header.
func headerLine(br *bufio.Reader) (string, error) {
	line, err := br.ReadSlice('\n')
	// Hand back a line cut short or too long
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(line), "\n"), nil
}

// fullHash reports whether a text is a full commit hash in lower case.
func fullHash(s string) bool {
	return plumbing.IsHash(s) && plumbing.NewHash(s).String() == s
}

// RemoteRefs lists the refs a remote serves over HTTPS with the commit each names, presenting the credential where one
// is given. It speaks HTTPS alone.
func (g Git) RemoteRefs(ctx context.Context, remote string, cred *Credential) (map[string]string, error) {
	u, err := url.Parse(remote)
	// Take an https:// address alone, which keeps the host's own files and keys and plain HTTP out of reach
	if err != nil || u.Scheme != "https" {
		return nil, fmt.Errorf("%w: %q, want an https:// address", ErrRemote, remote)
	}
	// Reach a remote through the client the caller gives alone
	if g.HTTP == nil {
		return nil, fmt.Errorf("%w: %s, with no client through the home's proxy", ErrRemote, u.Redacted())
	}
	ep, err := transport.NewEndpoint(remote)
	// Hand back an address the transport fails to read
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrRemote, u.Redacted(), err)
	}
	var auth transport.AuthMethod
	// Present the credential where one is given
	if cred != nil {
		auth = &githttp.BasicAuth{Username: cred.Username, Password: cred.Password}
	}
	session, err := githttp.NewClient(g.HTTP).NewUploadPackSession(ep, auth)
	// Hand back a session that fails to open
	if err != nil {
		return nil, fmt.Errorf("list the refs of %s: %w", u.Redacted(), err)
	}
	defer session.Close()
	adv, err := session.AdvertisedReferencesContext(ctx)
	// Hand back a remote that fails to answer
	if err != nil {
		return nil, fmt.Errorf("list the refs of %s: %w", u.Redacted(), err)
	}
	all, err := adv.AllReferences()
	// Hand back an advertisement that fails to read
	if err != nil {
		return nil, fmt.Errorf("list the refs of %s: %w", u.Redacted(), err)
	}
	refs := map[string]string{}
	// Keep each ref that names a commit
	for _, ref := range all {
		// Pass over a ref that points at another ref
		if ref.Type() != plumbing.HashReference {
			continue
		}
		refs[ref.Name().String()] = ref.Hash().String()
	}
	return refs, nil
}
