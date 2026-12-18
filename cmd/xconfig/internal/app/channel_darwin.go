//go:build darwin && cgo

package app

import (
	"context"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"

	sc "github.com/sxwebdev/xconfig/internal/securecli"
	local "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
)

func (r protected) call(ctx, parent context.Context, req sc.Request) (sc.Result, error) {
	var response sc.Result
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return response, sc.ErrTrust
	}
	for _, fd := range pair {
		syscall.CloseOnExec(fd)
	}
	file := os.NewFile(uintptr(pair[0]), "cli")
	peer := os.NewFile(uintptr(pair[1]), "helper")
	defer func() { _ = peer.Close() }()
	conn, err := net.FileConn(file)
	_ = file.Close()
	if err != nil {
		return response, sc.ErrTrust
	}
	defer func() { _ = conn.Close() }()
	child := exec.CommandContext(parent, r.pair.helper.Path)
	child.ExtraFiles = []*os.File{peer}
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	child.WaitDelay = 2*time.Minute + 5*time.Second
	child.Cancel = func() error { return child.Process.Signal(syscall.SIGTERM) }
	if err = child.Start(); err != nil {
		return response, sc.ErrTrust
	}
	_ = peer.Close()
	// Never send values until both running images have passed verification.
	var protocol int
	if conn.SetDeadline(time.Now().Add(15*time.Second)) != nil ||
		sc.Send(conn, r.client) != nil || sc.Receive(conn, &protocol, 64) != nil || protocol != sc.Protocol ||
		!r.helper.CheckChild(child.Process.Pid) || ctx.Err() != nil {
		_ = child.Process.Kill()
		_ = child.Wait()
		return response, sc.ErrTrust
	}
	req.Namespace, req.App, req.Profile = r.base.project.Namespace, r.base.project.App, r.base.project.Profile
	if sc.Send(conn, req) != nil || conn.SetDeadline(time.Time{}) != nil {
		_ = child.Process.Kill()
		_ = child.Wait()
		return response, sc.ErrTrust
	}
	receiveErr := sc.Receive(conn, &response, sc.MaxMessage)
	waitErr := child.Wait()
	if receiveErr != nil {
		return sc.Result{}, sc.ErrTrust
	}
	if waitErr != nil && (parent.Err() == nil || child.ProcessState == nil || !child.ProcessState.Success()) {
		return sc.Result{}, waitErr
	}
	if response.Failure != "" {
		for _, known := range []error{local.ErrRetireKey, local.ErrMigrationRequired, local.ErrDirectMigration, local.ErrNotInitialized, local.ErrExists, local.ErrInvalidConfig, local.ErrKeyUnavailable, local.ErrCorruptedStorage, local.ErrInvalidValue, local.ErrSecretNotFound, local.ErrUnsupported, context.Canceled} {
			if known.Error() == response.Failure {
				return sc.Result{}, known
			}
		}
		return sc.Result{}, local.ErrAccessDenied
	}
	return response, nil
}
