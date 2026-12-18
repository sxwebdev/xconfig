package securecli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestVerifiedRelease(t *testing.T) {
	prev := CLIKey
	defer func() { CLIKey = prev }()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	CLIKey = hex.EncodeToString(pub)
	previousHelper := HelperKey
	defer func() { HelperKey = previousHelper }()
	HelperKey = strings.Repeat("a", 64)
	m := Manifest{CLI, "v0.8.0", "darwin", "arm64", 1, strings.Repeat("a", 40), strings.Repeat("c", 64), "xconfig-1"}
	sign := func(m Manifest) Proof {
		b, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		return Proof{m, ed25519.Sign(priv, b)}
	}
	p := sign(m)
	if err = p.Verify(CLI, "arm64", m.Version); err != nil {
		t.Fatal(err)
	}
	if p.Verify(Helper, "arm64", "") == nil || p.Verify(CLI, "amd64", "") == nil || p.Verify(CLI, "arm64", "v0.8.1") == nil {
		t.Fatal("role, architecture or version confusion")
	}
	modified := p
	modified.Manifest.CDHash = strings.Repeat("b", 40)
	if modified.Verify(CLI, "arm64", "") == nil {
		t.Fatal("unsigned change")
	}
	m.Version = "v0.7.1"
	if sign(m).Verify(CLI, "arm64", "") == nil {
		t.Fatal("downgrade")
	}
	m.Version = "v0.8.0"
	m.Protocol++
	if sign(m).Verify(CLI, "arm64", "") == nil {
		t.Fatal("protocol mismatch")
	}
	p.Signature[0] ^= 1
	if p.Verify(CLI, "arm64", "") == nil {
		t.Fatal("forgery")
	}
}

func TestFraming(t *testing.T) {
	var b bytes.Buffer
	src := Request{Operation: "run", Argv: []string{"example", "test"}}
	if err := Send(&b, src); err != nil {
		t.Fatal(err)
	}
	var dst Request
	wire := b.Bytes()
	for _, bad := range [][]byte{nil, wire[:len(wire)-1], {0xff, 0xff, 0xff, 0xff}, {0, 0, 0, 0}} {
		if Receive(bytes.NewReader(bad), &dst, MaxMessage) == nil {
			t.Fatal("accepted invalid frame")
		}
	}
	if Receive(&b, &dst, MaxMessage) != nil || dst.Operation != src.Operation || len(dst.Argv) != 2 {
		t.Fatal("round trip")
	}
}
