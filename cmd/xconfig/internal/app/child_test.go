//go:build darwin || linux

package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestRunChildShutdown(t *testing.T) {
	for _, tc := range []struct {
		name      string
		terminate bool
		code      int
	}{
		{"terminal interrupt", false, 0},
		{"supervisor termination", true, 0},
		{"failed shutdown", false, 17},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent, terminate := context.WithCancel(t.Context())
			defer terminate()
			ctx, interrupt := context.WithCancel(parent)
			defer interrupt()
			// A second signal during the drain is a forced, unsuccessful exit.
			child := exec.CommandContext(ctx, "/bin/sh", "-c", `
				trap 'trap "exit 99" INT TERM; echo draining; read finish; exit "$1"' INT TERM
				echo ready
				while :; do read line; done
			`, "child", fmt.Sprint(tc.code))
			in, err := child.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = in.Close() }()
			out, w := io.Pipe()
			defer func() { _ = out.Close() }()
			child.Stdout = w
			done := make(chan error, 1)
			go func() {
				defer func() { _ = w.Close() }()
				done <- runChild(parent, child, 5*time.Second)
			}()
			lines := bufio.NewScanner(out)
			if !lines.Scan() || lines.Text() != "ready" {
				t.Fatal("child did not start")
			}
			if tc.terminate {
				terminate()
			} else {
				// Simulate the single Ctrl+C delivered to both processes.
				interrupt()
				if err := child.Process.Signal(os.Interrupt); err != nil {
					t.Fatal(err)
				}
			}
			if !lines.Scan() || lines.Text() != "draining" {
				t.Fatal("child did not begin graceful shutdown")
			}
			if _, err := fmt.Fprintln(in, "finish"); err != nil {
				t.Fatal(err)
			}
			err = <-done
			if tc.code == 0 {
				if err != nil {
					t.Fatal(err)
				}
			} else if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != tc.code {
				t.Fatalf("want exit %d, got %v", tc.code, err)
			}
		})
	}
}
