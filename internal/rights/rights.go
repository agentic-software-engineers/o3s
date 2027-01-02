// Package rights reads what a token may do, with the real token on the host and never in the cage, and keeps each read
// in the home's state folder with the moment it came.
//
// A token endpoint's answer names an OAuth grant's rights in its scope, as RFC 6749 section 5.1 names it, and an app's
// installation token's rights in its permissions, beside the repositories it reaches and its expires_at, as the
// installation-token schema of descriptions/api.github.com/api.github.com.yaml in github/rest-api-description at
// f6e4f83 describes the answer of POST /app/installations/{installation_id}/access_tokens. A classic token's answers
// name its rights in the X-OAuth-Scopes header, as content/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps.md
// of github/docs at 4dc0c86 documents. A token
// whose answers leave that header out holds rights the read cannot know, and the page that lists them stands in their
// place. Such a token reads as fine-grained, the kind the read cannot tell apart from an app's installation token used
// as a plain secret, whose answers leave the header out alike.
//
// GitHub's answers name a token's end in the GitHub-Authentication-Token-Expiration header, which github/docs at
// 42fad8b leaves undocumented and the recorded answers of octokit.rb's spec/cassettes show, as in
// Octokit_Client_Environments/_environments/lists_environments.json at 6d02a4b. The read takes it as a hint alone,
// which fills an end the user left open.
package rights

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// File is the name of the record in a home's state folder.
const File = "rights.json"

// ScopesHeader is the header a forge names a classic token's rights in.
const ScopesHeader = "X-OAuth-Scopes"

// ExpiresHeader is the header GitHub names a token's end in, and expiresLayout the form it names the end in.
const (
	ExpiresHeader = "GitHub-Authentication-Token-Expiration"
	expiresLayout = "2006-01-02 15:04:05 -0700"
)

// Kind is how a token's rights come: from a sign-in's scope, an app's permissions, a classic token's header, or none.
type Kind string

// The kinds of token, by where their rights come from.
const (
	OAuth       Kind = "oauth"
	App         Kind = "app"
	Classic     Kind = "classic"
	FineGrained Kind = "fine-grained"
)

// Rights is what a token may do as a read on the host found it, and when that read came.
type Rights struct {
	Kind Kind `json:"kind"`
	// Rights are what the token may do, each as its forge names it, an app's permission as name:level.
	Rights []string `json:"rights,omitempty"`
	// Repositories are the repositories an app's token reaches, empty for one that reaches every repository it may.
	Repositories []string `json:"repositories,omitempty"`
	// Unknown marks rights the read cannot know, which the page Link names lists.
	Unknown bool   `json:"unknown,omitempty"`
	Link    string `json:"link,omitempty"`
	// Expires is when the token ends, and zero for one whose read names no end.
	Expires time.Time `json:"expires,omitzero"`
	// Read is when the host read the rights.
	Read time.Time `json:"read,omitzero"`
}

// answer holds the fields of a token endpoint's answer that name a token's rights.
type answer struct {
	Scope        *string           `json:"scope"`
	Permissions  map[string]string `json:"permissions"`
	Repositories []struct {
		FullName string `json:"full_name"`
	} `json:"repositories"`
	ExpiresAt time.Time `json:"expires_at"`
}

// FromAnswer reads the rights a token endpoint's answer names, in JSON or as a form whatever media type it names, and
// reports whether it names any: an app's permissions first, then an OAuth grant's scope.
func FromAnswer(body []byte) (Rights, bool) {
	var a answer
	// Read a form answer by its scope alone, the one field of these a form carries
	if err := json.Unmarshal(body, &a); err != nil {
		form, err := url.ParseQuery(string(body))
		// Name no rights for an answer in neither shape
		if err != nil || !form.Has("scope") {
			return Rights{}, false
		}
		return Rights{Kind: OAuth, Rights: split(form.Get("scope"))}, true
	}
	// Take an app's permissions, each at its level, with the repositories it reaches and its end
	if len(a.Permissions) > 0 {
		r := Rights{Kind: App, Expires: a.ExpiresAt}
		// Name each permission at its level, in the order of the names
		for _, name := range slices.Sorted(maps.Keys(a.Permissions)) {
			r.Rights = append(r.Rights, name+":"+a.Permissions[name])
		}
		// Name each repository the token reaches
		for _, repo := range a.Repositories {
			r.Repositories = append(r.Repositories, repo.FullName)
		}
		return r, true
	}
	// Take a grant's scope, where the answer names one
	if a.Scope != nil {
		return Rights{Kind: OAuth, Rights: split(*a.Scope)}, true
	}
	return Rights{}, false
}

// FromHeader reads a classic token's rights from the header its answer names them in, and hands back unknown rights
// with the page that lists them where the answer leaves the header out.
func FromHeader(h http.Header, name, link string) Rights {
	values, named := h[http.CanonicalHeaderKey(name)]
	// Name the rights unknown where the answer leaves the header out
	if !named {
		return Rights{Kind: FineGrained, Unknown: true, Link: link}
	}
	return Rights{Kind: Classic, Rights: split(strings.Join(values, ","))}
}

// split names each right a list holds, split at spaces as RFC 6749 section 3.3 lists a scope and at commas as
// GitHub's answers and its X-OAuth-Scopes header do.
func split(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ' ' || r == ',' })
}

// Ask reads a token's rights on the host at the moment given: it asks the endpoint named with the real token as a
// bearer, then reads the header named in the answer, or names the page that lists the rights where the answer leaves
// the header out, with the token's end where the answer names one. An endpoint that turns the token away names no
// rights, so its status comes back instead.
func Ask(ctx context.Context, c *http.Client, read, header, link, token string, now time.Time) (Rights, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, read, http.NoBody)
	// Hand back an endpoint that fails to form a request
	if err != nil {
		return Rights{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.Do(req)
	// Hand back an endpoint that fails to answer
	if err != nil {
		return Rights{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	// Hand back the status of an endpoint that turns the token away
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Rights{}, fmt.Errorf("%s answered %s", read, resp.Status)
	}
	r := FromHeader(resp.Header, header, link)
	r.Read = now
	// Take the end the answer names, in the one form GitHub names it in
	if end, err := time.Parse(expiresLayout, resp.Header.Get(ExpiresHeader)); err == nil {
		r.Expires = end.UTC()
	}
	return r, nil
}

// levels ranks the levels a permission takes, each reaching what the ones before it reach.
var levels = []string{"read", "write", "admin"}

// Beyond names the rights held that none of the needed ones covers: a right none of them names, or a permission at a
// higher level than the one they name. Where the features need none, it names every right held.
func Beyond(held, need []string) []string {
	var out []string
	// Name every right that no needed one covers
	for _, h := range held {
		// Name a right beyond every needed one
		if !slices.ContainsFunc(need, func(n string) bool { return covers(n, h) }) {
			out = append(out, h)
		}
	}
	return out
}

// covers reports whether a needed right covers a held one: the same right, or the same permission at a level at or
// above the held one's.
func covers(need, held string) bool {
	// Cover the same right
	if need == held {
		return true
	}
	np, nl, nOK := strings.Cut(need, ":")
	hp, hl, hOK := strings.Cut(held, ":")
	ni, hi := slices.Index(levels, nl), slices.Index(levels, hl)
	return nOK && hOK && np == hp && ni >= 0 && hi >= 0 && hi <= ni
}

// Load hands back the rights the record at the path keeps, by name, and none where it is yet to be written.
func Load(path string) (map[string]Rights, error) {
	data, err := os.ReadFile(path)
	// Read a record yet to be written as empty
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Rights{}, nil
	}
	// Hand back a record that fails to read
	if err != nil {
		return nil, err
	}
	out := map[string]Rights{}
	// Hand back a record that fails to decode
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out, nil
}

// Keep writes a token's rights into the record at the path under its name, in place of the read before.
func Keep(path, name string, r Rights) error {
	held, err := Load(path)
	// Hand back a record that fails to read, keeping it as it stands
	if err != nil {
		return err
	}
	held[name] = r
	data, err := json.Marshal(held)
	// Hand back rights that fail to encode
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}
