package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImport(t *testing.T) {
	for _, tc := range []struct{ name, ext, body, key, value string }{
		{"dotenv", ".env", "TOKEN='a=b'\nPORT=8080", "TOKEN", "a=b"},
		{"yaml", ".yaml", "db:\n  password: fake\n", "DB_PASSWORD", "fake"},
		{"array", ".json", `{"nodes":[{"port":8443}]}`, "NODES_0_PORT", "8443"},
		{"large-id", ".json", `{"client":{"id":9007199254740993}}`, "CLIENT_ID", "9007199254740993"},
		{"duplicate-json", ".json", `{"key":1,"key":2}`, "", ""},
		{"escaped-json", ".json", `{"token":"abc\u0064"}`, "TOKEN", "abcd"},
		{"collision", ".yaml", "db_password: first\ndb:\n  password: duplicate", "", ""},
		{"duplicate", ".env", "TOKEN=one\nTOKEN=two\n", "", ""},
		{"bad-json", ".json", "TOKEN: bad", "", ""},
		{"binary", ".env", "TOKEN=\xff", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "source"+tc.ext)
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			var keys []string
			if tc.key != "" {
				keys = []string{tc.key}
			}
			m, err := readFile(path, keys)
			if tc.key == "" {
				if !errors.Is(err, errImport) {
					t.Fatal("invalid import accepted")
				}
				return
			}
			if err != nil || len(m) != 1 || m[tc.key] != tc.value {
				t.Fatal("incorrect import", err)
			}
		})
	}
}

func TestStandalone(t *testing.T) {
	t.Setenv("XCONFIG_APP", "fixture")
	path := filepath.Join(t.TempDir(), "test.env")
	if err := os.WriteFile(path, []byte("TOKEN=canary\nOTHER=canary"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct {
		args []string
		want string
		ok   bool
	}{
		{[]string{"--version"}, "xconfig version v1.2.3", true},
		{[]string{"import", "--dry-run", "--from", path, "--keys", "TOKEN"}, `["TOKEN"]`, true},
		{[]string{"set", "--key", "TOKEN", "--canary"}, "", false},
		{[]string{"destroy", "--yes=canary"}, "", false},
		{[]string{"destroy"}, "", false},
		{[]string{"init", "--app", "../canary"}, "", false},
	} {
		var out, diag bytes.Buffer
		err := Run(t.Context(), append([]string{"xconfig"}, a.args...), &out, &diag, "v1.2.3")
		if a.ok != (err == nil) || !strings.Contains(out.String(), a.want) || strings.Contains(out.String()+diag.String()+ErrorMessage(err), "canary") {
			t.Fatalf("invalid result for %q", a.args[0])
		}
	}
}
