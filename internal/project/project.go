// Package project reads the repositories o3s project clones, and names the folders the cage keeps them in.
package project

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Dir is where the cage keeps every project, the projects volume.
const Dir = "/home/ubuntu/projects"

// defaultHost is the host a repository names where it leaves the host out.
const defaultHost = "github.com"

// ErrInvalid marks a repository or project name o3s fails to read.
var ErrInvalid = errors.New("invalid")

// Repository is a repository o3s project clones.
type Repository struct {
	// Host is the host the clone connects to, and Port the port it opens there.
	Host string
	Port int
	// User is the user a clone over SSH logs in as, empty where the repository names none.
	User string
	// Owner is the path before the repository's name, its owner or group.
	Owner string
	// Name is the repository's name, which names its folder.
	Name string
	// URL is what git clones from.
	URL string
	// SSH marks a clone over SSH, which needs the SSH agent.
	SSH bool
}

// FullName names a repository as owner/name.
func (r Repository) FullName() string {
	return r.Owner + "/" + r.Name
}

// Short names a repository as host/owner/name, the form Parse reads back.
func (r Repository) Short() string {
	return r.Host + "/" + r.FullName()
}

// Path is the folder the cage keeps the repository in, by host, owner and name.
func (r Repository) Path() string {
	return path.Join(Dir, r.Short())
}

// At reads the repository a folder of the projects volume holds, and reports whether the folder is one.
func At(folder string) (Repository, bool) {
	rest, ok := strings.CutPrefix(folder, Dir+"/")
	// Report a folder outside the projects volume
	if !ok {
		return Repository{}, false
	}
	r, err := parse(rest)
	return r, err == nil && r.Path() == folder
}

// Remote reads the address of a clone's remote as one another machine clones from, without the credentials and the
// query it may carry, and reports whether it is one.
func Remote(address string) (string, bool) {
	r, err := parse(address)
	// Turn away an address o3s fails to read, and a path that only reads as a short form
	if err != nil || r.URL != address {
		return "", false
	}
	// Take git's short SSH form as it is, which has no place for a password
	if !strings.Contains(address, "://") {
		return address, true
	}
	u, err := url.Parse(address)
	// Turn away an address that fails to read
	if err != nil {
		return "", false
	}
	clean := url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}
	// Keep the user a clone over SSH logs in as
	if r.User != "" {
		clean.User = url.User(r.User)
	}
	return clean.String(), true
}

// scpLike matches git's short SSH form, user@host:path.
var scpLike = regexp.MustCompile(`^([A-Za-z0-9._-]+)@([A-Za-z0-9.-]+):(.+)$`)

// segment matches one folder of a project's path.
var segment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// label matches one dot-separated label of a host's name, the shape a host takes in an https:// address.
var label = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// Parse reads a repository given as a URL, in git's short SSH form, or as host/owner/name or owner/name on the default host, the short forms cloned over SSH.
func Parse(arg string) (Repository, error) {
	r, err := parse(arg)
	// Name the forms o3s takes when the argument fails to match them
	if err != nil {
		return Repository{}, fmt.Errorf("%w repository %q, want owner/repo, host/owner/repo or a git URL: %w", ErrInvalid, arg, err)
	}
	return r, nil
}

// parse reads a repository and hands back why it fails to.
func parse(arg string) (Repository, error) {
	// Read git's short SSH form
	if m := scpLike.FindStringSubmatch(arg); m != nil && !strings.Contains(arg, "://") {
		r, err := fromPath(m[2], 22, m[3], arg, true)
		r.User = m[1]
		return r, err
	}
	// Read a URL by its scheme
	if strings.Contains(arg, "://") {
		u, err := url.Parse(arg)
		// Hand back a URL that fails to read
		if err != nil {
			return Repository{}, err
		}
		port := map[string]int{"ssh": 22, "https": 443}[u.Scheme]
		// Take the two schemes the allowlist lets through as a clone
		if port == 0 {
			return Repository{}, fmt.Errorf("scheme %q, want ssh or https", u.Scheme)
		}
		// Take the port the URL names
		if p := u.Port(); p != "" {
			port, err = strconv.Atoi(p)
			// Hand back a port that fails to read as a number
			if err != nil {
				return Repository{}, err
			}
		}
		r, err := fromPath(u.Hostname(), port, u.Path, arg, u.Scheme == "ssh")
		// Take the user a clone over SSH logs in as
		if u.Scheme == "ssh" {
			r.User = u.User.Username()
		}
		return r, err
	}
	parts := strings.Split(arg, "/")
	// Read owner/repo on the default host
	if len(parts) == 2 {
		return short(defaultHost, arg)
	}
	// Read host/owner/repo, the owner with any subgroups
	if len(parts) >= 3 && strings.Contains(parts[0], ".") {
		return short(parts[0], strings.Join(parts[1:], "/"))
	}
	return Repository{}, errors.New("no form matches")
}

// short builds the SSH clone of a repository named in short form.
func short(host, p string) (Repository, error) {
	p = strings.TrimSuffix(p, ".git")
	r, err := fromPath(host, 22, p, "git@"+host+":"+p+".git", true)
	r.User = "git"
	return r, err
}

// fromPath builds a repository from its host and the path that names its owner and name.
func fromPath(host string, port int, p, cloneURL string, ssh bool) (Repository, error) {
	p = strings.TrimSuffix(strings.Trim(p, "/"), ".git")
	parts := append([]string{host}, strings.Split(p, "/")...)
	// Turn away a path that lacks an owner
	if len(parts) < 3 {
		return Repository{}, errors.New("want a host, an owner and a name")
	}
	// Require a host of dot-separated labels, each with a character or more
	for l := range strings.SplitSeq(host, ".") {
		// Name the host whose label breaks the shape
		if !label.MatchString(l) {
			return Repository{}, fmt.Errorf("host %q, want dot-separated labels of letters, digits and dashes", host)
		}
	}
	// Turn away any part that fails to make a folder of its own in the projects volume
	for _, part := range parts {
		// Name the part that would leave its place
		if !segment.MatchString(part) || strings.Trim(part, ".") == "" {
			return Repository{}, fmt.Errorf("%q makes no folder", part)
		}
	}
	n := len(parts) - 1
	return Repository{Host: host, Port: port, Owner: strings.Join(parts[1:n], "/"), Name: parts[n], URL: cloneURL, SSH: ssh}, nil
}
