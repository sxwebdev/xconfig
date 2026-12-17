package xconfig

import (
	"errors"

	"github.com/sxwebdev/xconfig/flat"
	"github.com/sxwebdev/xconfig/plugins"
)

var ErrProtectedSecret = errors.New("xconfig: protected field supplied by an untrusted source")

// Arbitrary decoders can assign entire structs. Guard the result immediately,
// including fresh map and slice entries, before any subsequent plugin runs.
type guardedSource struct {
	source plugins.Walker
	target any
}

func (g *guardedSource) Walk(target any) error { g.target = target; return g.source.Walk(target) }
func (g *guardedSource) Parse() error {
	// A previous Parse may have populated the same caller-owned struct. Do
	// not pass those credentials to a public decoder or a SetDefaults hook.
	if _, err := g.clearSecrets(); err != nil {
		return err
	}
	parseErr := g.source.Parse()
	rejected, err := g.clearSecrets()
	if err != nil {
		return err
	}
	if rejected {
		return ErrProtectedSecret
	}
	if parseErr != nil {
		return errors.New("xconfig: invalid protected configuration source")
	}
	return nil
}

func (g *guardedSource) clearSecrets() (bool, error) {
	fields, err := flat.View(g.target)
	if err != nil {
		return false, err
	}
	found := false
	for _, f := range fields {
		if flat.Sensitive(f) && !f.IsZero() {
			if err := flat.Clear(f); err != nil {
				return false, err
			}
			found = true
		}
	}
	return found, nil
}
