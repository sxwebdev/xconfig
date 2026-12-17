package app

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	adapter "github.com/sxwebdev/xconfig/cli/urfavecli"
)

func TestGitProject(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ url, namespace, app string }{
		{"https://user:canary@GitHub.com:443/Team/Repo.git?token=canary#canary", "github.com/Team", "Repo"},
		{"git@github.com:Team/Repo.git", "github.com/Team", "Repo"},
		{"ssh://git@GITHUB.COM:22/Team/Repo/", "github.com/Team", "Repo"},
		{"git://example.org:9418/api.git", "example.org", "api"},
		{"https://gitlab.example.com/company/payments/backend/api.git", "gitlab.example.com/company/payments/backend", "api"},
		{"git@gitlab.example.com:company/wallets/backend/api.git", "gitlab.example.com/company/wallets/backend", "api"},
		{"ssh://git@code.example.org:6611/org/platform/infra/releases/common/api.git", "code.example.org:6611/org/platform/infra/releases/common", "api"},
		{"http://code.example.org:8080/onedev/Team%20A/api.v2.git/", "code.example.org:8080/onedev/Team A", "api.v2"},
		{"git@[::1]:group/repo.git", "[::1]/group", "repo"},
		{"ssh://[::1]:2222/team/project", "[::1]:2222/team", "project"},
	} {
		ns, app, err := gitProject(tc.url)
		if err != nil || ns != tc.namespace || app != tc.app {
			t.Errorf("%s: %q %q %v", tc.url, ns, app, err)
		}
	}
	for _, raw := range []string{"", "/dir/repo", "../repo", "file:///tmp/api.git", "file:/tmp/api", "C:/tmp/api", "https:/gitlab.org/path", "https://host:65536/app", "ssh://host:0/app", "https://host/../app", "git@host:team//app", "git@host:team/.git", "https://host/team%2Fapp", "ssh://host/%2E%2E/api", "https://host/", "unknown://host/api", "https://canary@host:%/app", "git@host:team/repo\n"} {
		if _, _, err := gitProject(raw); !errors.Is(err, errGit) {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestCheckout(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, key := range []string{"XCONFIG_APP", "XCONFIG_NAMESPACE", "XCONFIG_PROFILE", "XCONFIG_SESSION", "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), "git", args...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("remote", "add", "origin", "https://alice:canary@gitlab.example.org/org/team/api.git?token=canary")
	git("remote", "add", "upstream", "ssh://git@code.example.org:6611/org/team/api.git")
	run := func(t *testing.T, want error, args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		err := Run(t.Context(), append([]string{"xconfig"}, args...), &out, &diag, "test")
		if !errors.Is(err, want) || strings.Contains(out.String()+diag.String()+ErrorMessage(err), "canary") {
			t.Fatalf("%v: %v", args, err)
		}
		return out.String()
	}
	preview := func(t *testing.T, want adapter.Project, flags ...string) {
		t.Helper()
		out := run(t, nil, append([]string{"init", "--dry-run"}, flags...)...)
		var got adapter.Project
		if json.Unmarshal([]byte(out), &got) != nil || got != want {
			t.Fatalf("got %s, want %+v", out, want)
		}
	}
	id := adapter.Project{Namespace: "gitlab.example.org/org/team", App: "api", Profile: "local"}
	preview(t, id)
	preview(t, adapter.Project{Namespace: "code.example.org:6611/org/team", App: "api", Profile: "local"}, "--remote", "upstream")
	run(t, errUnbound, "status")
	run(t, errGit, "init", "--remote", "https://alice:canary@host/api", "--dry-run")
	run(t, errGitConflict, "init", "--app", "manual", "--from-git", "--dry-run")
	run(t, adapter.ErrUsage, "init", "--namespace", "team", "--dry-run")
	id.Profile = "dev"
	if err := bindProject(t.Context(), "origin", id); err != nil {
		t.Fatal(err)
	}
	raw := git("config", "--local", "--get", bindingKey)
	if strings.Contains(raw, "canary") || strings.Contains(raw, "alice") {
		t.Fatal("credential persisted")
	}
	if err := os.Mkdir("sub", 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir("sub")
	preview(t, id)
	t.Run("supervised shell", func(t *testing.T) {
		t.Setenv("XCONFIG_SESSION", "/test/session")
		t.Setenv("XCONFIG_APP", id.App)
		t.Setenv("XCONFIG_NAMESPACE", id.Namespace)
		t.Setenv("XCONFIG_PROFILE", "qa")
		preview(t, adapter.Project{App: id.App, Namespace: id.Namespace, Profile: "qa"})
		t.Setenv("XCONFIG_NAMESPACE", "gitlab.example.org/other/team")
		run(t, errChanged, "init", "--dry-run")
	})
	t.Run("empty explicit identity", func(t *testing.T) {
		run(t, adapter.ErrUsage, "init", "--app=", "--dry-run")
		run(t, adapter.ErrUsage, "init", "--profile=", "--dry-run")
	})
	preview(t, adapter.Project{Namespace: id.Namespace, App: id.App, Profile: "qa"}, "--profile", "qa")
	git("remote", "set-url", "origin", "git@gitlab.example.org:org/team/api.git")
	preview(t, id)
	git("remote", "set-url", "origin", "git@gitlab.example.org:other/team/api.git")
	run(t, errChanged, "status")
	run(t, errChanged, "init", "--dry-run")
	preview(t, adapter.Project{Namespace: "gitlab.example.org/other/team", App: "api", Profile: "local"}, "--from-git")
	if git("config", "--local", "--get", bindingKey) != raw {
		t.Fatal("preview changed binding")
	}
	git("config", "--local", bindingKey, "invalid")
	run(t, errChanged, "status")
	preview(t, adapter.Project{App: "manual", Profile: "local"}, "--app", "manual")
	t.Setenv("XCONFIG_NAMESPACE", "company/env")
	t.Setenv("XCONFIG_APP", "envapp")
	t.Setenv("XCONFIG_PROFILE", "test")
	preview(t, adapter.Project{Namespace: "company/env", App: "envapp", Profile: "test"})
	preview(t, adapter.Project{Namespace: "company/flag", App: "flag", Profile: "local"}, "--app", "flag", "--namespace", "company/flag", "--profile", "local")
	run(t, errGitConflict, "init", "--remote", "origin", "--dry-run")
}
