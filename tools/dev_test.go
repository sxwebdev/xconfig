//go:build ignore

package main

import (
	"os"
	"strings"
	"testing"
)

func TestWorkspaceUsesEveryModule(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("CHANGELOG.md", []byte("## v0.7.0 — 2026-12-17\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := workspace(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("go.work")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "go 1.27.0\n\ntoolchain go1.27.5\n") {
		t.Fatal("generated workspace uses an unexpected Go version")
	}
	for _, module := range modules {
		if !strings.Contains(string(data), "\t./"+module+"\n") {
			t.Fatalf("workspace does not use %s:\n%s", module, data)
		}
	}
	if !strings.Contains(string(data), prefix+"/cli/urfavecli v0.7.0 => ./cli/urfavecli") {
		t.Fatalf("missing checkout pin:\n%s", data)
	}
}
