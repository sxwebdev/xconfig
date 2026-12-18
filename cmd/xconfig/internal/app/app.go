// Package app composes the command with native storage and interactive I/O.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	adapter "github.com/sxwebdev/xconfig/cli/urfavecli"
	sc "github.com/sxwebdev/xconfig/internal/securecli"
	local "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
	"github.com/urfave/cli/v3"
	"golang.org/x/term"
)

type runner struct {
	*local.Manager
	project    adapter.Project
	bindRemote string
}

func (r runner) List(ctx context.Context) ([]adapter.Entry, error) {
	items, err := r.Manager.List(ctx)
	result := make([]adapter.Entry, len(items))
	for i, e := range items {
		result[i] = adapter.Entry(e)
	}
	return result, err
}

func (r runner) Init(ctx context.Context) error {
	if r.bindRemote == "" {
		return r.Manager.Init(ctx)
	}
	if err := r.EnsureProfile(ctx); err != nil {
		return err
	}
	return bindProject(ctx, r.bindRemote, r.project)
}

type invocation struct {
	version string
	args    []string
}

func (i invocation) resolve(ctx context.Context, c *cli.Command) (adapter.Target, error) {
	id, remote, err := resolveProject(ctx, c)
	if err != nil {
		return adapter.Target{}, err
	}
	cfg := local.Config{Namespace: id.Namespace, App: id.App, Profile: id.Profile}
	if c.Name == "init" && c.Bool("direct") {
		cfg.Access = local.AccessDirect
	}
	m, err := local.NewManager(&cfg)
	if err != nil {
		return adapter.Target{}, err
	}
	return i.target(c, runner{m, id, remote})
}

func Run(parent context.Context, args []string, out, errout io.Writer, version string) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt)
	defer stop()

	inv := invocation{version, args}
	cfg := adapter.Config{
		Name: "xconfig", EnableGit: true, Resolve: inv.resolve, EnableDestroy: true, ReadFile: readFile,
		ReadSecret: func(ctx context.Context) (string, error) {
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				return "", errTerminal
			}
			_, _ = fmt.Fprint(errout, "Value: ")
			b, e := term.ReadPassword(int(os.Stdin.Fd()))
			defer clear(b)
			_, _ = fmt.Fprintln(errout)
			if e != nil {
				return "", errTerminal
			}
			return string(b), ctx.Err()
		},
		Launch: func(ctx context.Context, r adapter.Runner, argv []string) error {
			if len(argv) == 0 {
				shell := os.Getenv("SHELL")
				if !filepath.IsAbs(shell) {
					shell = "/bin/sh"
				}
				argv = []string{shell}
			}
			if protected, ok := r.(interface {
				launch(context.Context, context.Context, []string) error
			}); ok {
				return protected.launch(ctx, parent, argv)
			}
			target := r.(runner)
			return target.Run(ctx, func(socket string) error {
				child := exec.CommandContext(ctx, argv[0], argv[1:]...)
				child.Env = append(os.Environ(), "XCONFIG_SESSION="+socket, "XCONFIG_NAMESPACE="+target.project.Namespace, "XCONFIG_APP="+target.project.App, "XCONFIG_PROFILE="+target.project.Profile)
				child.Stdin = os.Stdin
				child.Stdout = out
				child.Stderr = errout
				return runChild(parent, child, 2*time.Minute)
			})
		},
	}
	extra := inv.platform(&cfg)
	command, err := adapter.Command(cfg)
	if err != nil {
		return err
	}
	command.Commands = append(command.Commands, extra...)
	command.Version = version
	command.Writer = out
	command.ErrWriter = errout
	command.ExitErrHandler = func(context.Context, *cli.Command, error) {}
	return command.Run(ctx, args)
}

// The terminal delivers Ctrl+C to the whole foreground process group. Sending
// another signal can force a service out of its graceful shutdown. A SIGTERM
// addressed only to xconfig, on the other hand, needs forwarding.
func runChild(parent context.Context, child *exec.Cmd, grace time.Duration) error {
	child.WaitDelay = grace
	child.Cancel = func() error {
		if parent.Err() != nil {
			return child.Process.Signal(syscall.SIGTERM)
		}
		return nil
	}
	err := child.Run()
	// CommandContext reports cancellation even when the child drained and
	// exited successfully. Preserve startup errors and unsuccessful exits.
	if errors.Is(err, context.Canceled) && child.ProcessState != nil && child.ProcessState.Success() {
		return nil
	}
	return err
}

var errTerminal = errors.New("set requires an interactive terminal")

// ErrorMessage never echoes arbitrary decoder, command-line or OS error text.
func ErrorMessage(err error) string {
	for _, e := range []error{
		sc.ErrTrust, sc.ErrInstall, sc.ErrBrew, sc.ErrTransfer, local.ErrMigrationRequired, local.ErrHelperRequired, local.ErrDirectMigration,
		local.ErrRetireKey, local.ErrNotInitialized, local.ErrExists, local.ErrAccessDenied,
		local.ErrInvalidConfig, local.ErrKeyUnavailable, local.ErrCorruptedStorage, local.ErrSecretNotFound,
		local.ErrSessionRequired, local.ErrSessionClosed, local.ErrInvalidValue, local.ErrUnsupported,
		adapter.ErrUsage, errGitConflict, errGit, errUnbound, errChanged, errBind, errTerminal, errImport, context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return "command failed; see --help"
}
