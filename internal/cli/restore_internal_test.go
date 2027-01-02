package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// unshown are the fields a saved home's list leaves out: the ones each machine chooses for itself, which a restore
// clears, the schema's address, which o3s writes, and who asked for an entry, which opens nothing by itself.
var unshown = map[string]bool{"isolation": true, "appArmorProfile": true, "$schema": true, "neededBy": true}

// shown is what the list prints for the settings and the home's own part of the config.
func shown(c config.Config, own home.Own) string {
	var out strings.Builder
	brings(&out, portable.Home{Own: own}, c, secrets.Store{})
	return out.String()
}

// filled gives a value and every value in it a content: one element per list, and a text in the form its field takes.
func filled(t *testing.T, v reflect.Value, name string) {
	t.Helper()
	kind := v.Kind()
	// Fill by the value's kind
	switch {
	case kind == reflect.Struct:
		// Fill every field
		for i := range v.NumField() {
			filled(t, v.Field(i), v.Type().Field(i).Name)
		}
	case kind == reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		filled(t, v.Elem(), name)
	case kind == reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		filled(t, v.Index(0), name)
	case kind == reflect.Map:
		v.Set(reflect.MakeMapWithSize(v.Type(), 1))
		key, elem := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		filled(t, key, name)
		filled(t, elem, name)
		v.SetMapIndex(key, elem)
	case kind == reflect.Bool:
		v.SetBool(true)
	case kind == reflect.Int:
		v.SetInt(fixture.Port)
	case name == "Expires":
		// Give an end a time to come
		v.SetString(time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	case kind == reflect.String:
		v.SetString(strings.ToLower(name) + "-" + fixture.Message)
	default:
		t.Fatalf("Setup: %s is a %s, which the test has to learn to fill", name, kind)
	}
}

// eachField empties every field below a value in turn, calls the check with the field's path, and puts the field back.
func eachField(v reflect.Value, path string, check func(path string)) {
	// Look into a list and a pointer, which the fields of their struct follow
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Struct {
		// Take the one element a filled list holds
		if v.Kind() == reflect.Slice {
			v = v.Index(0)
		} else {
			v = v.Elem()
		}
	}
	// Stop at a value without fields
	if v.Kind() != reflect.Struct {
		return
	}
	// Empty each field
	for i := range v.NumField() {
		field := v.Type().Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		// Leave out a field the list leaves out by choice
		if unshown[name] {
			continue
		}
		f := v.Field(i)
		eachField(f, path+"."+field.Name, check)
		old := reflect.New(f.Type()).Elem()
		old.Set(f)
		f.SetZero()
		check(path + "." + field.Name)
		f.Set(old)
	}
}

// The list a user agrees to shows every field a saved home can set, so a field the settings gain later has to join it.
func TestBringsShowsEveryFieldOfTheSettings(t *testing.T) {
	var c config.Config
	filled(t, reflect.ValueOf(&c).Elem(), "Config")
	own := home.Own{
		Features:     json.RawMessage(`{"` + fixture.Feature + `":{}}`),
		ContainerEnv: json.RawMessage(`{"` + fixture.PlainName + `":"` + fixture.Message + `"}`),
		InstallOrder: json.RawMessage(`["` + fixture.Feature + `"]`),
		Secrets:      json.RawMessage(`{"` + fixture.Secret + `":{"description":"` + fixture.SecretPurpose + `","documentationUrl":"` + fixture.TokenSettings + `"}}`),
	}
	whole := shown(c, own)
	fields := 0
	check := func(path string) {
		fields++
		// Report a field whose absence leaves the list as it is
		if shown(c, own) == whole {
			t.Errorf("the list reads the same without %s, want it shown", path)
		}
	}

	eachField(reflect.ValueOf(&c).Elem(), "Config", check)
	eachField(reflect.ValueOf(&own).Elem(), "Own", check)

	// Require the walk to reach into the lists
	if fields < 30 {
		t.Errorf("the walk reached %d fields, want the fields of every part", fields)
	}
}

// A secret this machine holds a value for is named with each place the saved home sends it, and one that comes from the
// folder is left to its own line.
func TestBringsNamesEachValueOfThisMachine(t *testing.T) {
	var store secrets.Store
	// Stop when the value stays unstored
	if _, err := store.Set(fixture.Secret, fixture.SecretValue); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	bound := []config.Binding{{Name: fixture.Secret}, {Name: fixture.OtherSecret}}
	c := config.Config{
		Hosts: []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: bound}},
		Jobs:  []config.Job{{Name: fixture.Job, Secrets: []config.JobSecret{{Name: fixture.Secret, Host: fixture.Subdomain}}, Plain: []string{fixture.Secret}}},
	}
	var out strings.Builder

	brings(&out, portable.Home{}, c, store)

	const own = "! This machine's own value of "
	// Require a line for each place
	for _, where := range []string{"goes to " + fixture.Host, "goes to " + fixture.Subdomain, "goes to the job " + fixture.Job} {
		// Report a place the list keeps quiet about
		if !strings.Contains(out.String(), own+fixture.Secret+" "+where+"\n") {
			t.Errorf("the list lacks %q for %s:\n%s", own+fixture.Secret, where, out.String())
		}
	}
	// Require no claim on a value that comes from the folder
	if strings.Contains(out.String(), own+fixture.OtherSecret) || strings.Contains(out.String(), fixture.SecretValue) {
		t.Errorf("the list claims a value of the folder or shows one:\n%s", out.String())
	}
}
