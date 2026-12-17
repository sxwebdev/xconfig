package xconfiglocal

import (
	"bytes"
	"context"
	"encoding/base64"
	"os/exec"
)

// Use the desktop Secret Service. Never put a credential in argv or the environment.
func secretTool(ctx context.Context, op, id string, key []byte) ([]byte, error) {
	args := []string{op}
	if op == "store" {
		args = append(args, "--label=xconfig "+id)
	}
	args = append(args, "service", "com.sxwebdev.xconfig.v1", "account", id)
	cmd := exec.CommandContext(ctx, "/usr/bin/secret-tool", args...)
	if key != nil {
		cmd.Stdin = bytes.NewReader(base64.StdEncoding.AppendEncode(nil, key))
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	if op != "lookup" {
		return nil, nil
	}
	b, err := base64.StdEncoding.DecodeString(string(out))
	if err != nil || len(b) != 32 {
		return nil, ErrKeyUnavailable
	}
	return b, nil
}

func (systemRing) authorize(ctx context.Context, scope string) error {
	if exec.CommandContext(ctx, "/usr/bin/zenity", "--question", "--text=Unlock xconfig profile "+scope+"?").Run() != nil {
		return ErrAccessDenied
	}
	return nil
}

func (systemRing) add(ctx context.Context, id string, key []byte) error {
	_, err := secretTool(ctx, "store", id, key)
	return err
}

func (systemRing) remove(ctx context.Context, id string) error {
	_, err := secretTool(ctx, "clear", id, nil)
	return err
}

func (systemRing) load(ctx context.Context, id string) ([]byte, error) {
	return secretTool(ctx, "lookup", id, nil)
}
