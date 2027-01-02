package rights

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// NewFineGrained is the page GitHub makes a fine-grained token on, which fills the token's fields in from its query,
// as GitHub Docs (github/docs 42fad8b, managing-your-personal-access-tokens.md) list them.
const NewFineGrained = "https://github.com/settings/personal-access-tokens/new"

// The longest name and description the page takes, as GitHub Docs list them.
const (
	nameLimit        = 40
	descriptionLimit = 1024
)

// Prefill is what a new token is filled in with: its name, what it is for, how many days it lasts, and the rights it
// needs, each as its forge names it.
type Prefill struct {
	Name, Description string
	Days              int
	Need              []string
}

// Prefilled hands back the page that makes a token, filled in where it is GitHub's page of fine-grained tokens: the
// name and the description cut to the length the page takes, the days it lasts, and each right the need names as an
// app's permission at a level. Every other page, and every right without a level, the page has no field for, so those
// come back as they are.
func Prefilled(page string, p Prefill) string {
	u, err := url.Parse(page)
	// Leave a page other than GitHub's page of fine-grained tokens as it is
	if err != nil || u.Scheme+"://"+u.Host+u.Path != NewFineGrained {
		return page
	}
	q := u.Query()
	q.Set("name", cut(p.Name, nameLimit))
	// Fill in what the token is for where the home names it
	if p.Description != "" {
		q.Set("description", cut(p.Description, descriptionLimit))
	}
	// Fill in how long the token lasts where the renewal names it
	if p.Days > 0 {
		q.Set("expires_in", strconv.Itoa(p.Days))
	}
	// Fill in every permission at its level
	for _, right := range p.Need {
		// Take a right named as a permission at a level the page takes
		if name, level, ok := strings.Cut(right, ":"); ok && slices.Contains(levels, level) {
			q.Set(name, level)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// cut shortens a text to a number of characters.
func cut(s string, limit int) string {
	r := []rune(s)
	// Keep a text that fits
	if len(r) <= limit {
		return s
	}
	return string(r[:limit])
}
