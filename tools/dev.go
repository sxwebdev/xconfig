//go:build ignore

// Developer checks are run explicitly with go run tools/dev.go <command>.
package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

const prefix = "github.com/sxwebdev/xconfig"

var modules = []string{
	".",
	"decoders/xconfigdotenv",
	"decoders/xconfigjson",
	"decoders/xconfigyaml",
	"sourcers/xconfigvault",
	"sourcers/xconfiglocal",
	"cli/urfavecli",
	"cmd/xconfig",
	"watchers/xconfigfsnotify",
	"tests/integration",
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := dispatch(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func dispatch(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: go run tools/dev.go workspace|check|verify-install")
	}
	if _, err := os.Stat("xconfig.go"); err != nil {
		return errors.New("run developer tools from the repository root")
	}
	switch args[0] {
	case "verify-install":
		return verifyInstall(ctx)
	case "workspace":
		return workspace()
	case "check":
		return check(ctx)
	default:
		return fmt.Errorf("unknown developer command %q", args[0])
	}
}

// workspace writes the go.work that builds every module against the others in
// this checkout. Published manifests carry no replace directives, so before a
// release is tagged they only build within this workspace.
func workspace() error {
	version, err := releaseVersion()
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("go 1.27.0\n\ntoolchain go1.27.5\n\nuse (\n")
	for _, module := range append(modules, "cmd/xconfig-keychain") {
		fmt.Fprintf(&b, "\t./%s\n", module)
	}
	b.WriteString(")\n\nreplace (\n")
	for _, module := range modules[:len(modules)-1] {
		name := prefix
		if module != "." {
			name += "/" + module
		}
		fmt.Fprintf(&b, " %s %s => ./%s\n", name, version, module)
	}
	b.WriteString(")\n")
	return os.WriteFile("go.work", []byte(b.String()), 0o644)
}

func releaseVersion() (string, error) {
	data, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		return "", err
	}
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	match := regexp.MustCompile(`(?m)^## (v[^ ]+) — [0-9]{4}-[0-9]{2}-[0-9]{2}$`).FindStringSubmatch(normalized)
	if match == nil || !regexp.MustCompile(`^v[01]\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)$`).MatchString(match[1]) {
		return "", errors.New("changelog needs a stable release version")
	}
	return match[1], nil
}

func check(ctx context.Context) error {
	if err := workspace(); err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	// A module directory may hold a go.work of its own; use the generated one.
	env := []string{"GOWORK=" + filepath.Join(root, "go.work")}
	for _, module := range append(modules, "cmd/xconfig-keychain") {
		if err := run(ctx, module, env, "go", "vet", "./..."); err != nil {
			return err
		}
		if err := run(ctx, module, env, "go", "test", "./...", "-race", "-count=1"); err != nil {
			return err
		}
	}
	for _, m := range []string{"sourcers/xconfiglocal", "cli/urfavecli"} {
		b, err := os.ReadFile(filepath.Join(m, "go.mod"))
		if err != nil {
			return err
		}
		if m == "sourcers/xconfiglocal" && strings.Contains(string(b), "urfave") || m == "cli/urfavecli" && strings.Contains(string(b), "xconfiglocal") {
			return fmt.Errorf("unexpected CLI or keychain dependency in %s", m)
		}
	}
	manifest, err := os.ReadFile("go.mod")
	if err != nil {
		return err
	}
	if strings.Contains(string(manifest), "require") {
		return errors.New("core must have no external dependencies")
	}
	return nil
}

func run(ctx context.Context, dir string, env []string, args ...string) error {
	fmt.Printf("+ %s [%s]\n", strings.Join(args, " "), dir)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func fileURL(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func verifyInstall(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "go", "env", "GOMODCACHE")
	cacheBytes, err := cmd.Output()
	if err != nil {
		return err
	}
	cache := strings.TrimSpace(string(cacheBytes))
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp("", "xconfig-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	proxy := filepath.Join(temp, "proxy")
	version, err := releaseVersion()
	if err != nil {
		return err
	}
	for _, module := range modules[:len(modules)-1] {
		source := filepath.Join(root, module)
		name := prefix
		if module != "." {
			name += "/" + module
		}
		versions := filepath.Join(proxy, filepath.FromSlash(name), "@v")
		if err := os.MkdirAll(versions, 0o755); err != nil {
			return err
		}
		manifest, err := os.ReadFile(filepath.Join(source, "go.mod"))
		if err != nil {
			return err
		}
		if strings.Contains(string(manifest), "replace ") {
			return fmt.Errorf("published manifest has replace: %s", name)
		}
		for suffix, content := range map[string][]byte{
			".mod":  manifest,
			".info": []byte(fmt.Sprintf(`{"Version":%q,"Time":"2026-10-01T00:00:00Z"}`, version)),
		} {
			if err := os.WriteFile(filepath.Join(versions, version+suffix), content, 0o644); err != nil {
				return err
			}
		}
		if err := os.WriteFile(filepath.Join(versions, "list"), []byte(version+"\n"), 0o644); err != nil {
			return err
		}
		if err := moduleZip(source, name+"@"+version, filepath.Join(versions, version+".zip")); err != nil {
			return err
		}
	}
	vars := map[string]string{
		"GOWORK": "off", "GOPRIVATE": "", "GONOPROXY": "none", "GONOSUMDB": prefix + "*", "GOSUMDB": "off",
		"GOPROXY":    fileURL(proxy) + "," + fileURL(filepath.Join(cache, "cache", "download")),
		"GOMODCACHE": filepath.Join(temp, "modcache"), "GOBIN": filepath.Join(temp, "bin"),
	}
	var env []string
	for k, v := range vars {
		env = append(env, k+"="+v)
	}
	if err := run(ctx, temp, env, "go", "install", prefix+"/cmd/xconfig@latest"); err != nil {
		return err
	}
	binary := "xconfig"
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	err = run(ctx, temp, env, filepath.Join(temp, "bin", binary), "--version")
	return err
}

func moduleZip(source, name, target string) (err error) {
	file, err := os.Create(target)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(file)
	defer func() { err = errors.Join(err, archive.Close(), file.Close()) }()
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == source {
			return nil
		}
		if entry.IsDir() {
			if strings.HasPrefix(entry.Name(), ".") || slices.Contains([]string{"build", "frontend", "node_modules"}, entry.Name()) {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || strings.HasPrefix(entry.Name(), ".") || slices.Contains([]string{"go.work", "go.work.sum"}, entry.Name()) {
			return nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		writer, err := archive.Create(name + "/" + filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(writer, input)
		return errors.Join(err, input.Close())
	})
}
