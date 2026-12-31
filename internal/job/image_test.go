package job_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// The pinned cage image and the bridge an image is made from.
var (
	cageRef   = release.CageImage + ":" + fixture.CageVersion + "@" + fixture.CageDigest
	bridgeRef = release.BridgeImage + ":" + fixture.Version + "@" + fixture.BridgeDigest
)

// featureID is the id of a feature in the test store, with its major version.
func featureID(name string) string {
	return fixture.Store + "/" + name + ":1"
}

// homeWith writes a home whose dev container config holds the text, and loads the config.
func homeWith(t *testing.T, text string) *devcontainer.Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, devcontainer.File)
	_ = os.MkdirAll(filepath.Dir(path), 0o750)
	// Stop when the config stays unwritten
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatalf("Setup: WriteFile = %v", err)
	}
	dc, err := devcontainer.Load(dir)
	// Stop when the config fails to load
	if err != nil {
		t.Fatalf("Setup: Load = %v", err)
	}
	return dc
}

// aHome is a home with two features, the first with an option.
func aHome(t *testing.T) *devcontainer.Config {
	t.Helper()
	return homeWith(t, `{
		// The home's features
		"features": {
			"`+featureID(fixture.Feature)+`": {"version": "`+fixture.Version+`"},
			"`+featureID(fixture.OtherFeature)+`": {}
		}
	}`)
}

// A job's features come from the home's own list by their names, each with its tag and options.
func TestFeaturesTakeTheHomesTagAndOptions(t *testing.T) {
	dc := aHome(t)

	got, err := job.Features(dc, []string{fixture.Feature})

	want := []job.Feature{{ID: featureID(fixture.Feature), Options: map[string]any{"version": fixture.Version}}}
	// Require the home's feature with its tag and options
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Features = %v, diff (-want +got):\n%s", err, diff)
	}
}

// A feature the home lacks fails the job, naming the feature.
func TestFeaturesTurnAwayAFeatureTheHomeLacks(t *testing.T) {
	dc := aHome(t)

	_, err := job.Features(dc, []string{fixture.ThirdFeature})

	// Require a failure that names the feature
	if !errors.Is(err, job.ErrUnknownFeature) || !strings.Contains(err.Error(), fixture.ThirdFeature) {
		t.Errorf("Features(%s) = %v, want %v naming it", fixture.ThirdFeature, err, job.ErrUnknownFeature)
	}
}

// A name two stores share is turned away, naming both.
func TestFeaturesTurnAwayANameTwoStoresShare(t *testing.T) {
	other := fixture.NestedStore + "/" + fixture.Feature + ":1"
	dc := homeWith(t, `{"features": {"`+featureID(fixture.Feature)+`": {}, "`+other+`": {}}}`)

	_, err := job.Features(dc, []string{fixture.Feature})

	// Require a failure that names both
	if err == nil || !strings.Contains(err.Error(), featureID(fixture.Feature)) || !strings.Contains(err.Error(), other) {
		t.Errorf("Features(%s) = %v, want a failure naming %s and %s", fixture.Feature, err, featureID(fixture.Feature), other)
	}
}

// devcontainerOf reads the dev container config of an image's files.
func devcontainerOf(t *testing.T, img job.Image) map[string]any {
	t.Helper()
	var dc map[string]any
	// Stop when the config fails to read
	if err := json.Unmarshal(img.Files[".devcontainer/devcontainer.json"], &dc); err != nil {
		t.Fatalf("devcontainer.json = %v", err)
	}
	return dc
}

// pinned makes the image of pinned references, stopping the test where they read as unpinned.
func pinned(t *testing.T, cage, bridge string, ca []byte, features []job.Feature) job.Image {
	t.Helper()
	img, err := job.ImageOf(cage, bridge, ca, features)
	// Stop when the references read as unpinned
	if err != nil {
		t.Fatalf("Setup: ImageOf = %v", err)
	}
	return img
}

// proxyCA is the public cert of a CA in the form the home's proxy keeps it.
func proxyCA(t *testing.T) []byte {
	t.Helper()
	ca, _ := certtest.CA(t)
	return certtest.PEM(t, ca)
}

// A job's image folds the proxy's CA into the cage's trust store before its features, so every feature it builds
// through the proxy trusts the proxy, as the cage's own image does.
func TestImageTrustsTheProxysCABeforeItsFeatures(t *testing.T) {
	ca := proxyCA(t)

	img := pinned(t, cageRef, bridgeRef, ca, nil)

	dockerfile := string(img.Files[".devcontainer/Dockerfile"])
	trust := "COPY ca.crt /usr/local/share/ca-certificates/o3s-proxy-ca.crt\nRUN update-ca-certificates\n"
	// Require the CA among the image's files, folded in right on the cage image
	if !cmp.Equal(img.Files[".devcontainer/ca.crt"], ca) || !strings.Contains(dockerfile, "FROM "+cageRef+"\n"+trust) {
		t.Errorf("ImageOf = Dockerfile %q, want the CA folded in on FROM %s:\n%s", dockerfile, cageRef, trust)
	}
}

// A job's image without the proxy's CA stays unmade, as its features would fail to trust the proxy they build through.
func TestImageTurnsAwayAMissingCA(t *testing.T) {
	_, err := job.ImageOf(cageRef, bridgeRef, nil, nil)

	// Require the missing CA named
	if !errors.Is(err, job.ErrNoCA) {
		t.Errorf("ImageOf = %v, want %v", err, job.ErrNoCA)
	}
}

// A cage or bridge image named without its digest makes no job image, as only a digest pins what the job runs on.
func TestImageTurnsAwayAnUnpinnedReference(t *testing.T) {
	refs := map[string][2]string{
		"cage":   {release.CageImage + ":" + fixture.CageVersion, bridgeRef},
		"bridge": {cageRef, release.BridgeImage + ":" + fixture.Version},
	}
	// Try each unpinned reference
	for name, r := range refs {
		t.Run(name, func(t *testing.T) {
			_, err := job.ImageOf(r[0], r[1], proxyCA(t), nil)

			// Require the reference turned away
			if !errors.Is(err, job.ErrUnpinned) {
				t.Errorf("ImageOf = %v, want %v", err, job.ErrUnpinned)
			}
		})
	}
}

// A job's image builds on the pinned cage image with the bridge and the job's features alone.
func TestImageBuildsOnTheCageWithTheBridgeAndTheFeatures(t *testing.T) {
	features := []job.Feature{{ID: featureID(fixture.Feature), Options: map[string]any{"version": fixture.Version}}}

	img := pinned(t, cageRef, bridgeRef, proxyCA(t), features)

	dockerfile := string(img.Files[".devcontainer/Dockerfile"])
	got := devcontainerOf(t, img)["features"]
	want := map[string]any{featureID(fixture.Feature): map[string]any{"version": fixture.Version}}
	// Require the cage and the bridge in the Dockerfile, and the features in the config
	if !strings.Contains(dockerfile, "FROM "+cageRef) || !strings.Contains(dockerfile, "FROM "+bridgeRef) || !cmp.Equal(got, want) {
		t.Errorf("ImageOf = Dockerfile %q, features %v, want FROM %s and %s with %v", dockerfile, got, cageRef, bridgeRef, want)
	}
}

// The same inputs make the same tag, and any other input another.
func TestImageTagFollowsEveryInput(t *testing.T) {
	features := []job.Feature{{ID: featureID(fixture.Feature), Options: map[string]any{}}}
	ca := proxyCA(t)
	base := pinned(t, cageRef, bridgeRef, ca, features)

	again := pinned(t, cageRef, bridgeRef, ca, features)
	others := []job.Image{
		pinned(t, release.CageImage+":"+fixture.NewerCageVersion+"@"+fixture.NewerCageDigest, bridgeRef, ca, features),
		pinned(t, cageRef, release.BridgeImage+":"+fixture.NewerVersion+"@"+fixture.NewerBridgeDigest, ca, features),
		pinned(t, cageRef, bridgeRef, proxyCA(t), features),
		pinned(t, cageRef, bridgeRef, ca, []job.Feature{{ID: featureID(fixture.Feature), Options: map[string]any{"version": fixture.Version}}}),
		pinned(t, cageRef, bridgeRef, ca, nil),
	}

	// Require the same tag for the same inputs
	if again.Tag != base.Tag || !strings.HasPrefix(base.Tag, job.ImageName+":") {
		t.Errorf("ImageOf twice = %s and %s, want one tag named %s", base.Tag, again.Tag, job.ImageName)
	}
	// Require another tag for every other input
	for i, o := range others {
		// Name an input whose change leaves the tag
		if o.Tag == base.Tag {
			t.Errorf("input %d changed, tag stayed %s", i, o.Tag)
		}
	}
}
