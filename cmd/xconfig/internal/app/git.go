package app

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var (
	errGit     = errors.New("cannot identify the Git fetch remote; check --remote or specify --namespace and --app")
	remoteName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_./-]*$`)
)

// Use Git's own interpretation of the fetch URL (including insteadOf).
// Never wrap a Git or URL error: either can contain embedded credentials.
func fromGit(ctx context.Context, remote string) (string, string, error) {
	if !remoteName.MatchString(remote) {
		return "", "", errGit
	}
	raw, err := exec.CommandContext(ctx, "git", "remote", "get-url", "--", remote).Output()
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	if err != nil {
		return "", "", errGit
	}
	return gitProject(strings.TrimSuffix(string(raw), "\n"))
}

var (
	scpURL           = regexp.MustCompile(`^(?:[^/@:\s]+@)?(\[[0-9a-fA-F:._]+\]|[^\s/:@]+):(.+)$`)
	gitHost          = regexp.MustCompile(`^[a-z0-9_][a-z0-9_.-]*$`)
	localOrMalformed = regexp.MustCompile(`(?i)^(?:[a-z]|file|https?|ssh|git|git\+ssh|ssh\+git):/`)
)

// gitProject keeps every path component, regardless of hosting provider.
// Only the hostname is case-insensitive. Do not clean untrusted path segments.
func gitProject(raw string) (string, string, error) {
	if strings.ContainsAny(raw, "\r\n\x00\\") {
		return "", "", errGit
	}
	var host, path, port string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
			return "", "", errGit
		}
		defaultPort := map[string]string{"http": "80", "https": "443", "ssh": "22", "git+ssh": "22", "ssh+git": "22", "git": "9418"}[u.Scheme]
		if defaultPort == "" || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
			return "", "", errGit
		}
		host, path = u.Hostname(), u.Path
		if u.Port() != "" {
			n, err := strconv.ParseUint(u.Port(), 10, 16)
			if err != nil || n == 0 {
				return "", "", errGit
			}
			port = strconv.FormatUint(n, 10)
			if port == defaultPort {
				port = ""
			}
		}
	} else {
		match := scpURL.FindStringSubmatch(raw)
		if match == nil || localOrMalformed.MatchString(raw) {
			return "", "", errGit
		}
		host, path = match[1], match[2]
		if strings.HasPrefix(host, "[") {
			host = host[1 : len(host)-1]
		}
	}
	host = strings.ToLower(host)
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() && ip.Zone() == "" {
		host = "[" + ip.String() + "]"
	} else if !gitHost.MatchString(host) {
		return "", "", errGit
	}
	if port != "" {
		host += ":" + port
	}
	path = strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/"), ".git")
	for part := range strings.SplitSeq(path, "/") {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\\r\n\x00") {
			return "", "", errGit
		}
	}
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return host + "/" + path[:i], path[i+1:], nil
	}
	return host, path, nil
}
