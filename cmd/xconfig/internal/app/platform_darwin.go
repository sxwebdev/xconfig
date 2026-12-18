package app

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"runtime"
	"syscall"

	adapter "github.com/sxwebdev/xconfig/cli/urfavecli"
	sc "github.com/sxwebdev/xconfig/internal/securecli"
	local "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
	"github.com/urfave/cli/v3"
)

func (i invocation) platform(cfg *adapter.Config) []*cli.Command {
	cfg.Flags = append(cfg.Flags, &cli.BoolFlag{Name: "legacy", Usage: "Use the original macOS backend for a v1 profile only"})
	cfg.Migrate = migrate
	group := &cli.Command{Name: "keychain", Usage: "Manage verified macOS components"}
	for _, name := range []string{"status", "verify", "install", "repair"} {
		group.Commands = append(group.Commands, &cli.Command{Name: name, Action: func(ctx context.Context, c *cli.Command) error {
			if c.Args().Len() != 0 {
				return adapter.ErrUsage
			}
			locations, err := locate(i.version)
			if err != nil {
				return err
			}
			if name == "install" || name == "repair" {
				if err = locations.install(ctx); err != nil {
					return err
				}
			}
			cp, cliErr := locations.cli.Check(sc.CLI, i.version)
			hp, helperErr := locations.helper.Check(sc.Helper, locations.helperVersion())
			source := "go"
			if locations.brew {
				source = "homebrew"
			}
			type status struct {
				Version  string
				Verified bool
			}
			state := struct {
				Platform, Architecture, Installation string
				CLI, Helper                          status
				Protocol                             int
				Compatible                           bool
			}{runtime.GOOS, runtime.GOARCH, source, status{i.version, cliErr == nil}, status{hp.Manifest.Version, helperErr == nil}, sc.Protocol, cliErr == nil && helperErr == nil}
			if name == "verify" && state.Compatible {
				if locations.self != locations.cli.Path {
					return syscall.Exec(locations.cli.Path, i.args, os.Environ())
				}
				probe := protected{pair: locations, client: cp, helper: hp}
				if _, err = probe.call(ctx, ctx, sc.Request{Operation: "inspect"}); err != nil {
					return err
				}
			}
			if err = json.MarshalEncode(jsontext.NewEncoder(c.Root().Writer), state); err != nil {
				return err
			}
			if name != "status" && !state.Compatible {
				return sc.ErrTrust
			}
			return nil
		}})
	}
	return []*cli.Command{group}
}

func (i invocation) target(c *cli.Command, r runner) (adapter.Target, error) {
	fallback := adapter.Target{Runner: r, Project: &r.project}
	if c.Name == "init" && c.Bool("dry-run") {
		return fallback, nil
	}
	version, mode, err := r.Inspect()
	if err != nil && (c.Name != "init" || !errors.Is(err, local.ErrNotInitialized)) {
		return adapter.Target{}, err
	}
	if c.Name == "migrate" {
		if c.Bool("legacy") {
			return adapter.Target{}, adapter.ErrUsage
		}
		if mode == local.AccessDirect {
			return adapter.Target{}, local.ErrDirectMigration
		}
		if version == 2 || c.Bool("dry-run") {
			return fallback, nil
		}
	} else {
		if c.Bool("legacy") || c.Name == "init" && c.Bool("direct") || mode == local.AccessDirect {
			if version == 2 {
				return adapter.Target{}, local.ErrHelperRequired
			}
			return fallback, nil
		}
		if version == 1 {
			return adapter.Target{}, local.ErrMigrationRequired
		}
	}
	pair, err := locate(i.version)
	if err != nil {
		return adapter.Target{}, err
	}
	proof, err := pair.cli.Check(sc.CLI, i.version)
	if err != nil {
		return adapter.Target{}, err
	}
	if pair.self != pair.cli.Path {
		// Re-exec before import reads a file or set requests terminal input.
		return adapter.Target{}, syscall.Exec(pair.cli.Path, i.args, os.Environ())
	}
	hp, err := pair.helper.Check(sc.Helper, pair.helperVersion())
	if err != nil {
		return adapter.Target{}, err
	}
	return adapter.Target{Runner: protected{base: r, pair: pair, client: proof, helper: hp, operation: c.Name}, Project: &r.project}, nil
}

type protected struct {
	base           runner
	pair           components
	client, helper sc.Proof
	operation      string
}

func migrate(ctx context.Context, runnerValue adapter.Runner, dry bool) (any, error) {
	type preview struct {
		adapter.Project
		From, To int
		Required bool
	}
	type result struct {
		adapter.Project
		Operation   string
		OK, Changed bool
		Version     int
	}
	switch r := runnerValue.(type) {
	case runner:
		version, mode, err := r.Inspect()
		if err != nil {
			return nil, err
		}
		if mode == local.AccessDirect {
			return nil, local.ErrDirectMigration
		}
		if dry {
			return preview{r.project, version, 2, version == 1}, nil
		}
		if version != 2 {
			return nil, local.ErrMigrationRequired
		}
		return result{r.project, "migrate", true, false, 2}, nil
	case protected:
		response, err := r.call(ctx, ctx, sc.Request{Operation: "migrate"})
		return result{r.base.project, "migrate", err == nil, response.Changed, 2}, err
	default:
		return nil, adapter.ErrUsage
	}
}

func (r protected) Init(ctx context.Context) error {
	_, err := r.call(ctx, ctx, sc.Request{Operation: "init", Overwrite: r.base.bindRemote != ""})
	if err == nil && r.base.bindRemote != "" {
		return bindProject(ctx, r.base.bindRemote, r.base.project)
	}
	return err
}

func (r protected) Set(ctx context.Context, k, v string) error {
	_, err := r.call(ctx, ctx, sc.Request{Operation: "set", Values: map[string]string{k: v}, Overwrite: true})
	return err
}

func (r protected) Unset(ctx context.Context, k string) error {
	_, err := r.call(ctx, ctx, sc.Request{Operation: "unset", Key: k})
	return err
}

func (r protected) Import(ctx context.Context, values map[string]string, overwrite bool) error {
	_, err := r.call(ctx, ctx, sc.Request{Operation: "import", Values: values, Overwrite: overwrite})
	return err
}

func (r protected) List(ctx context.Context) ([]adapter.Entry, error) {
	out, err := r.call(ctx, ctx, sc.Request{Operation: "list"})
	entries := make([]adapter.Entry, len(out.Entries))
	for i, v := range out.Entries {
		entries[i] = adapter.Entry(v)
	}
	return entries, err
}

func (r protected) Rotate(ctx context.Context) error {
	_, err := r.call(ctx, ctx, sc.Request{Operation: "rotate"})
	return err
}

func (r protected) Destroy(ctx context.Context) error {
	_, err := r.call(ctx, ctx, sc.Request{Operation: "destroy"})
	return err
}

func (r protected) launch(ctx, parent context.Context, argv []string) error {
	_, err := r.call(ctx, parent, sc.Request{Operation: r.operation, Argv: argv})
	return err
}
