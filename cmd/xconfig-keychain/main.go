//go:build darwin && cgo

// Command xconfig-keychain accepts one authenticated request on inherited fd 3.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	sc "github.com/sxwebdev/xconfig/internal/securecli"
	local "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
)

var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("xconfig-keychain version", version)
		return
	}
	if len(os.Args) != 1 {
		os.Exit(1)
	}
	os.Exit(serve())
}

func label(r sc.Request) (string, error) {
	switch r.Operation {
	case "run", "shell":
		if len(r.Argv) == 0 || r.Argv[0] == "" {
			return "", local.ErrInvalidConfig
		}
		name := r.Argv[0]
		if strings.ContainsAny(name, "\r\n\x00") || len(name) > 4096 {
			return "", local.ErrInvalidConfig
		}
		return fmt.Sprintf("%s %q", r.Operation, name), nil
	case "init", "set", "unset", "list", "import", "rotate", "destroy", "migrate":
		return r.Operation, nil
	default:
		return "", local.ErrInvalidConfig
	}
}

func execute(ctx, parent context.Context, grant sc.Admission, r sc.Request, out *sc.Result) error {
	if r.Operation == "inspect" {
		return nil
	}
	// Resolve PATH once, before the prompt. Launch the same path we display,
	// preserving argv[0] for programs that inspect their invocation name.
	var child *exec.Cmd
	if (r.Operation == "run" || r.Operation == "shell") && len(r.Argv) > 0 && grant.Verified() {
		child = exec.CommandContext(ctx, r.Argv[0], r.Argv[1:]...)
		if child.Err != nil {
			return local.ErrInvalidConfig
		}
		path, err := filepath.Abs(child.Path)
		if err != nil {
			return local.ErrInvalidConfig
		}
		child.Path = path
		r.Argv[0] = path
	}
	operation, err := label(r)
	if err != nil {
		return err
	}
	cfg := &local.Config{Namespace: r.Namespace, App: r.App, Profile: r.Profile}
	m, err := local.NewProtectedManager(grant, cfg, operation)
	if err != nil {
		return err
	}
	switch r.Operation {
	case "init":
		if r.Overwrite {
			return m.EnsureProfile(ctx)
		}
		return m.Init(ctx)
	case "set", "import":
		return m.Import(ctx, r.Values, r.Overwrite)
	case "unset":
		return m.Unset(ctx, r.Key)
	case "list":
		entries, e := m.List(ctx)
		for _, v := range entries {
			out.Entries = append(out.Entries, sc.Entry(v))
		}
		return e
	case "rotate":
		return m.Rotate(ctx)
	case "destroy":
		return m.Destroy(ctx)
	case "migrate":
		out.Changed, err = m.Migrate(ctx)
		return err
	case "run", "shell":
		return m.Run(ctx, func(socket string) error {
			if child == nil {
				return local.ErrInvalidConfig
			}
			child.Env = append(os.Environ(), "XCONFIG_SESSION="+socket, "XCONFIG_NAMESPACE="+r.Namespace, "XCONFIG_APP="+r.App, "XCONFIG_PROFILE="+r.Profile)
			child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
			child.WaitDelay = 2 * time.Minute
			child.Cancel = func() error {
				if parent.Err() != nil {
					return child.Process.Signal(syscall.SIGTERM)
				}
				return nil
			}
			err := child.Run()
			if errors.Is(err, context.Canceled) && child.ProcessState != nil && child.ProcessState.Success() {
				return nil
			}
			return err
		})
	}
	return local.ErrInvalidConfig
}

// The channel never carries an arbitrary system error, path or secret.
func handle(lifetime context.Context, grant sc.Admission, r sc.Request) (sc.Result, int) {
	parent, terminate := signal.NotifyContext(lifetime, syscall.SIGTERM)
	defer terminate()
	ctx, stop := signal.NotifyContext(parent, os.Interrupt)
	defer stop()
	var result sc.Result
	err := execute(ctx, parent, grant, r, &result)
	if err == nil {
		return result, 0
	}
	if child, ok := errors.AsType[*exec.ExitError](err); ok && child.ExitCode() > 0 {
		return result, child.ExitCode()
	}
	for _, known := range []error{local.ErrRetireKey, local.ErrMigrationRequired, local.ErrDirectMigration, local.ErrNotInitialized, local.ErrExists, local.ErrInvalidConfig, local.ErrKeyUnavailable, local.ErrCorruptedStorage, local.ErrInvalidValue, local.ErrSecretNotFound, local.ErrUnsupported, context.Canceled} {
		if errors.Is(err, known) {
			return sc.Result{Failure: known.Error()}, 0
		}
	}
	return sc.Result{Failure: local.ErrAccessDenied.Error()}, 0
}
