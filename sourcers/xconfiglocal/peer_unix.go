//go:build darwin || linux

package xconfiglocal

import (
	"net"
	"os"
)

// Only descendants of this single-command supervisor may use its socket.
// UID or socket permissions alone do not identify a development session.
func allowedPeer(conn *net.UnixConn) bool {
	return descendant(socketPID(conn), os.Getpid())
}

func isSupervisor(conn *net.UnixConn) bool {
	return descendant(os.Getpid(), socketPID(conn))
}

func socketPID(conn *net.UnixConn) int {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0
	}
	pid := 0
	if raw.Control(func(fd uintptr) { pid = peerPID(int(fd)) }) != nil {
		return 0
	}
	return pid
}

func descendant(pid, ancestor int) bool {
	if ancestor <= 1 || pid == ancestor {
		return false
	}
	for range 128 {
		if pid <= 1 {
			return false
		}
		pid = parentPID(pid)
		if pid == ancestor {
			return true
		}
	}
	return false
}
