//go:build darwin && cgo

package main

import (
	"context"
	"net"
	"os"
	"syscall"
	"time"

	sc "github.com/sxwebdev/xconfig/internal/securecli"
)

func serve() int {
	syscall.CloseOnExec(3)
	file := os.NewFile(3, "private-channel")
	if file == nil {
		return 1
	}
	defer func() { _ = file.Close() }()
	conn, err := net.FileConn(file)
	if err != nil {
		return 1
	}
	defer func() { _ = conn.Close() }()
	if conn.SetDeadline(time.Now().Add(15*time.Second)) != nil {
		return 1
	}
	var p sc.Proof
	if sc.Receive(conn, &p, sc.MaxProof) != nil {
		return 1
	}
	grant := p.CheckParent(file)
	if !grant.Verified() {
		return 1
	}
	if sc.Send(conn, sc.Protocol) != nil {
		return 1
	}
	var request sc.Request
	if sc.Receive(conn, &request, sc.MaxMessage) != nil || conn.SetDeadline(time.Time{}) != nil {
		return 1
	}
	// A dead client must not leave an orphaned authenticated session.
	lifetime, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { var b [1]byte; _, _ = conn.Read(b[:]); cancel() }()
	out, code := handle(lifetime, grant, request)
	if sc.Send(conn, out) != nil {
		return 1
	}
	return code
}
