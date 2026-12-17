//go:build !darwin && !linux

package xconfiglocal

import "net"

func allowedPeer(*net.UnixConn) bool { return false }

func isSupervisor(*net.UnixConn) bool { return false }
