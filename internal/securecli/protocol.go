package securecli

import (
	"encoding/binary"
	"encoding/json/v2"
	"io"
	"time"
)

// Admission is issued only after authenticating the invoking release CLI.
type Admission struct{ verified bool }

func (a Admission) Verified() bool { return a.verified }

// Each authenticated connection carries one operation. Only list metadata
// and fixed result codes travel back to the CLI.
type Request struct {
	Operation string
	Namespace string
	App       string
	Profile   string
	Values    map[string]string
	Key       string
	Overwrite bool
	Argv      []string
}
type Entry struct {
	Key     string
	Updated time.Time
}
type Result struct {
	Failure string
	Entries []Entry
	Changed bool
}

const MaxMessage = 32 << 20

func Send(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	defer clear(b)
	if err != nil || len(b) > MaxMessage {
		return ErrTrust
	}
	if err = binary.Write(w, binary.BigEndian, uint32(len(b))); err != nil {
		return ErrTrust
	}
	n, err := w.Write(b)
	if err != nil || n != len(b) {
		return ErrTrust
	}
	return nil
}

func Receive(r io.Reader, dst any, limit uint32) error {
	var size uint32
	if binary.Read(r, binary.BigEndian, &size) != nil || size == 0 || size > limit {
		return ErrTrust
	}
	b := make([]byte, size)
	defer clear(b)
	if _, err := io.ReadFull(r, b); err != nil || json.Unmarshal(b, dst, json.RejectUnknownMembers(true)) != nil {
		return ErrTrust
	}
	return nil
}
