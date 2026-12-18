//go:build darwin && cgo

package main

import (
	"errors"
	"strings"
	"testing"

	sc "github.com/sxwebdev/xconfig/internal/securecli"
	local "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
)

func TestAdmissionRequired(t *testing.T) {
	for _, op := range []string{"set", "init", "unset", "list", "import", "migrate", "destroy", "rotate", "run", "shell"} {
		req := sc.Request{App: "probe", Profile: "local", Operation: op, Argv: []string{"./cmd", "private-argument"}}
		label, err := label(req)
		if err != nil || strings.Contains(label, "private-argument") {
			t.Fatal("unsafe label")
		}
		if (op == "run" || op == "shell") && label != op+" \"./cmd\"" {
			t.Fatal("missing operation or path", label)
		}
		var result sc.Result
		if err = execute(t.Context(), t.Context(), sc.Admission{}, req, &result); !errors.Is(err, local.ErrAccessDenied) {
			t.Fatal("accepted unverified request", op)
		}
	}
	for _, op := range []string{"get-key", "dump", "run", "shell"} {
		if _, err := label(sc.Request{Operation: op}); err == nil {
			t.Fatal("accepted", op)
		}
	}
}
