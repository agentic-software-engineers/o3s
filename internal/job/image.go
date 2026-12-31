package job

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/registry"
)

// ImageName is the name every job's image goes by, its tag a hash of what it is made from.
const ImageName = "o3s-job"

// tagLength is how many hex digits of the hash a job's image's tag carries.
const tagLength = 24

// entry is the command of every job's container.
//
//go:embed job.sh
var entry []byte

// Where a job's container keeps what o3s hands it.
const (
	// entryPath is where a job's image keeps its command.
	entryPath = "/opt/o3s/job.sh"
	// bridgePath is where a job's image keeps the bridge to the host's sockets.
	bridgePath = "/opt/o3s/o3s-bridge"
)

// ErrUnknownFeature marks a job's feature the home's own list lacks.
var ErrUnknownFeature = errors.New("feature the home lacks")

// Feature is a feature a job's image installs: its id with the tag the home pins, and the options the home gives it.
type Feature struct {
	ID      string
	Options map[string]any
}

// Features finds each of a job's features in the home's own list by its name, the last part of its id, with the tag
// and options the home gives it.
func Features(dc *devcontainer.Config, names []string) ([]Feature, error) {
	installed := dc.Features()
	out := make([]Feature, 0, len(names))
	// Find every feature the job names
	for _, name := range names {
		var ids []string
		// Take every feature of the home that goes by the name
		for _, id := range installed {
			// Keep a feature whose id ends in the name
			if nameOf(id) == name {
				ids = append(ids, id)
			}
		}
		// Name a feature the home lacks, or one two of its stores offer
		if len(ids) != 1 {
			return nil, unfound(name, ids)
		}
		out = append(out, Feature{ID: ids[0], Options: dc.FeatureOptions(packageOf(ids[0]))})
	}
	return out, nil
}

// unfound names a feature the home lacks, or the features of the home that share its name.
func unfound(name string, ids []string) error {
	// Name a feature the home lacks
	if len(ids) == 0 {
		return fmt.Errorf("%w: %s, which o3s feature add installs", ErrUnknownFeature, name)
	}
	return fmt.Errorf("feature %s names %s alike, so the job needs one apart", name, strings.Join(ids, " and "))
}

// nameOf is the name a feature goes by, the last part of its id without the tag.
func nameOf(id string) string {
	ref, err := registry.ParseRef(id)
	// Take a local feature's folder name
	if err != nil {
		_, last, _ := strings.Cut(id, "/")
		return strings.TrimPrefix(last, "./")
	}
	return ref.ID
}

// packageOf is a feature's id without its tag, the name the home keeps its options by.
func packageOf(id string) string {
	// Take the package of a feature a store offers
	if ref, err := registry.ParseRef(id); err == nil {
		return ref.Package()
	}
	return id
}

// ErrUnpinned marks an image reference that names no digest, which pins what a job runs on.
var ErrUnpinned = errors.New("image reference without its digest")

// ErrNoCA marks a job's image without the public cert of the proxy its features build through.
var ErrNoCA = errors.New("job image without the proxy's CA")

// ImageOf is the image a job runs in: the cage image with the bridge to the host's sockets, both pinned by their
// digests, the proxy's CA in its trust store before the job's features, which build through that proxy, the job's
// command and the job's features alone, tagged by a hash of everything it is made from.
func ImageOf(cage, bridge string, ca []byte, features []Feature) (Image, error) {
	// Require a digest on each image the job builds on
	for _, ref := range []string{cage, bridge} {
		// Turn away a reference without its digest
		if !strings.Contains(ref, "@sha256:") {
			return Image{}, fmt.Errorf("%w: %s", ErrUnpinned, ref)
		}
	}
	// Require the CA the features trust the proxy by
	if len(ca) == 0 {
		return Image{}, ErrNoCA
	}
	dockerfile := "FROM " + bridge + " AS bridge\n" +
		"FROM " + cage + "\n" +
		"COPY ca.crt /usr/local/share/ca-certificates/o3s-proxy-ca.crt\n" +
		"RUN update-ca-certificates\n" +
		"COPY --from=bridge /o3s-bridge " + bridgePath + "\n" +
		"COPY job.sh " + entryPath + "\n"
	set := map[string]any{}
	// Name every feature with its options
	for _, f := range features {
		options := f.Options
		// Give a feature without options an empty set
		if options == nil {
			options = map[string]any{}
		}
		set[f.ID] = options
	}
	config, _ := json.MarshalIndent(map[string]any{"build": map[string]string{"dockerfile": "Dockerfile"}, "features": set}, "", "  ")
	files := map[string][]byte{
		".devcontainer/devcontainer.json": config,
		".devcontainer/Dockerfile":        []byte(dockerfile),
		".devcontainer/ca.crt":            ca,
		".devcontainer/job.sh":            entry,
	}
	return Image{Tag: ImageName + ":" + hashOf(files), Files: files}, nil
}

// hashOf hashes every file by its name and content, in the order of the names.
func hashOf(files map[string][]byte) string {
	h := sha256.New()
	// Take each file in the order of its name
	for _, name := range slices.Sorted(maps.Keys(files)) {
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00", name, len(files[name]))
		_, _ = h.Write(files[name])
	}
	return hex.EncodeToString(h.Sum(nil))[:tagLength]
}

// ensure builds the image on the transport's Docker unless that Docker holds it already, and hands back the ID the
// image goes by there, which names exactly the image the tag named at this moment.
func ensure(ctx context.Context, t Transport, img Image, log io.Writer) (string, error) {
	// Take the image the Docker holds under its tag
	if id, err := imageID(ctx, t, img.Tag); err == nil {
		return id, nil
	}
	// Hand back an image that fails to build
	if err := t.Build(ctx, img, log); err != nil {
		return "", fmt.Errorf("build the job's image %s: %w", img.Tag, err)
	}
	id, err := imageID(ctx, t, img.Tag)
	// Hand back a built image the Docker fails to name
	if err != nil {
		return "", fmt.Errorf("find the job's image %s: %w", img.Tag, err)
	}
	return id, nil
}

// imageID hands back the ID of the image the Docker holds under the tag.
func imageID(ctx context.Context, t Transport, tag string) (string, error) {
	var out tail
	// Hand back a tag the Docker lacks
	if err := t.Docker(ctx, []string{"image", "inspect", "--format", "{{.Id}}", tag}, nil, &out, io.Discard); err != nil {
		return "", err
	}
	id := strings.TrimSpace(out.String())
	// Turn away an answer other than an image ID
	if !strings.HasPrefix(id, "sha256:") {
		return "", fmt.Errorf("image %s answers with ID %q", tag, id)
	}
	return id, nil
}
