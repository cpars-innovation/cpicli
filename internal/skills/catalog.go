package skills

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/rs/zerolog/log"
)

// SourceGateway marks a skill from the cpictl gateway.
const SourceGateway = "gateway"

// Extra is a skill from outside the binary (the cpictl gateway). Its
// Files list every file, SKILL.md first.
type Extra struct {
	Skill
	// Read returns a file's bytes as they are served (verified).
	Read func(file string) ([]byte, error)
}

// Catalog joins the built-in skills and extra ones. A built-in skill wins
// on a name clash: the gateway can add skills, not replace the ones
// cpictl ships. The zero Catalog has the built-in skills only.
type Catalog struct {
	// Extra returns the extra skills (nil: none). It may block while they
	// are fetched.
	Extra func(ctx context.Context) []Extra

	warned sync.Map
}

// extras returns the extra skills without the clashing ones.
func (c *Catalog) extras(ctx context.Context) []Extra {
	if c == nil || c.Extra == nil {
		return nil
	}
	builtIn := Names()
	var out []Extra
	seen := map[string]bool{}
	for _, e := range c.Extra(ctx) {
		if slices.Contains(builtIn, e.Name) || seen[e.Name] {
			if _, done := c.warned.LoadOrStore(e.Name, true); !done {
				log.Warn().Msgf("skill %s from the %s is left out: cpictl has a skill of that name", e.Name, cmpSource(e.Source))
			}
			continue
		}
		seen[e.Name] = true
		e.Skill.Files = slices.Clone(e.Files)
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func cmpSource(s string) string {
	if s == SourceGateway {
		return "cpictl gateway"
	}
	return s
}

// List returns the built-in skills, then the extra ones.
func (c *Catalog) List(ctx context.Context) []Skill {
	res := List()
	for _, e := range c.extras(ctx) {
		res = append(res, e.Skill)
	}
	return res
}

// Names returns the names of List.
func (c *Catalog) Names(ctx context.Context) []string {
	var names []string
	for _, s := range c.List(ctx) {
		names = append(names, s.Name)
	}
	return names
}

// Find returns the skill with this name.
func (c *Catalog) Find(ctx context.Context, name string) (Skill, bool) {
	if s, ok := Find(name); ok {
		return s, true
	}
	if e, ok := c.extra(ctx, name); ok {
		return e.Skill, true
	}
	return Skill{}, false
}

func (c *Catalog) extra(ctx context.Context, name string) (Extra, bool) {
	for _, e := range c.extras(ctx) {
		if e.Name == name {
			return e, true
		}
	}
	return Extra{}, false
}

// Served returns a skill file as agents get it (see Served).
func (c *Catalog) Served(ctx context.Context, name, file string) ([]byte, error) {
	if _, ok := Find(name); ok {
		return Served(name, file)
	}
	e, ok := c.extra(ctx, name)
	if !ok || !slices.Contains(e.Files, file) {
		return nil, output.Usagef("skill %s has no file %q", name, file)
	}
	return e.Read(file)
}

// Read returns a file of a skill (default SKILL.md), as Read.
func (c *Catalog) Read(ctx context.Context, name, file string) (string, error) {
	if _, ok := Find(name); ok {
		return Read(name, file)
	}
	e, ok := c.extra(ctx, name)
	if !ok {
		return "", output.Usagef("no skill %q (skills: %s)", name, strings.Join(c.Names(ctx), ", "))
	}
	if file == "" {
		file = "SKILL.md"
	}
	if !slices.Contains(e.Files, file) {
		return "", output.Usagef("skill %s has no file %q (files: %s)", name, file, strings.Join(e.Files, ", "))
	}
	data, err := e.Read(file)
	return string(data), err
}

// HasExtra reports whether the catalog can have extra skills (a source is
// set), whatever it holds now.
func (c *Catalog) HasExtra() bool { return c != nil && c.Extra != nil }
