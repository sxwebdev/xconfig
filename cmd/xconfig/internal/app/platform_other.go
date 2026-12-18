//go:build !darwin

package app

import (
	adapter "github.com/sxwebdev/xconfig/cli/urfavecli"
	"github.com/urfave/cli/v3"
)

func (invocation) target(_ *cli.Command, r runner) (adapter.Target, error) {
	return adapter.Target{Runner: r, Project: &r.project}, nil
}

func (invocation) platform(*adapter.Config) []*cli.Command { return nil }
