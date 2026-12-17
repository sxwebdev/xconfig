package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/sxwebdev/xconfig/cmd/xconfig/internal/app"
)

var version string

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.Run(ctx, os.Args, os.Stdout, os.Stderr, binaryVersion(version, debug.ReadBuildInfo)); err != nil {
		if child, ok := errors.AsType[*exec.ExitError](err); ok && child.ExitCode() > 0 {
			os.Exit(child.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "xconfig:", app.ErrorMessage(err))
		os.Exit(1)
	}
}

func binaryVersion(override string, read func() (*debug.BuildInfo, bool)) string {
	if override != "" {
		return override
	}
	if info, ok := read(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
