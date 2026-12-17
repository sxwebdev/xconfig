package app

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"

	adapter "github.com/sxwebdev/xconfig/cli/urfavecli"
	"github.com/urfave/cli/v3"
)

var (
	errGitConflict = errors.New("cannot combine Git selection with --app, --namespace, XCONFIG_APP or XCONFIG_NAMESPACE")
	errUnbound     = errors.New("no project selected. Run xconfig init in your repository or specify --app")
	errChanged     = errors.New("the Git project changed or its binding is invalid. Review xconfig init --from-git --dry-run before rebinding with xconfig init --from-git")
	errBind        = errors.New("profile exists but Git binding failed. Check local Git config permissions and retry initialization")
)

// A local Git setting is shared by worktrees. It never contains a URL,
// credential, encryption key or socket address.
const bindingKey = "xconfig.project"

type binding struct {
	Remote string
	adapter.Project
}

func resolveProject(ctx context.Context, c *cli.Command) (adapter.Project, string, error) {
	id := adapter.Project{Namespace: c.String("namespace"), App: c.String("app"), Profile: c.String("profile")}
	if id.Profile == "" || c.IsSet("app") && id.App == "" || c.IsSet("namespace") && id.Namespace == "" {
		return id, "", adapter.ErrUsage
	}
	init := c.Name == "init"
	rebind := init && (c.Bool("from-git") || c.IsSet("remote"))
	if id.App != "" || id.Namespace != "" {
		if rebind {
			return id, "", errGitConflict
		}
		if id.App == "" {
			return id, "", adapter.ErrUsage
		}
		return id, "", nil
	}

	session := os.Getenv("XCONFIG_SESSION") != ""
	if session && rebind {
		return id, "", errGitConflict
	}
	// Read only the repository-local value. A changed remote must never silently
	// select another application's credentials, even when both names match.
	if !rebind {
		raw, err := exec.CommandContext(ctx, "git", "config", "--local", "--no-includes", "--get", bindingKey).Output()
		if ctx.Err() != nil {
			return id, "", ctx.Err()
		}
		if err == nil {
			var saved binding
			if json.Unmarshal(raw, &saved) != nil || saved.Remote == "" || saved.Profile == "" {
				return id, "", errChanged
			}
			ns, app, err := fromGit(ctx, saved.Remote)
			if err != nil || ns != saved.Namespace || app != saved.App {
				return id, "", errChanged
			}
			if session && (ns != os.Getenv("XCONFIG_NAMESPACE") || app != os.Getenv("XCONFIG_APP")) {
				return id, "", errChanged
			}
			if c.IsSet("profile") {
				saved.Profile = id.Profile
			}
			return saved.Project, "", nil
		}
		if !init || session {
			return id, "", errUnbound
		}
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
			return id, "", errGit
		}
	}
	remote := c.String("remote")
	ns, app, err := fromGit(ctx, remote)
	if err != nil {
		return id, "", err
	}
	id.Namespace, id.App = ns, app
	return id, remote, nil
}

func bindProject(ctx context.Context, remote string, id adapter.Project) error {
	data, err := json.Marshal(binding{remote, id})
	if err != nil {
		return errBind
	}
	if exec.CommandContext(ctx, "git", "config", "--local", "--replace-all", bindingKey, string(data)).Run() != nil {
		return errBind
	}
	return nil
}
