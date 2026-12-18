// Package urfavecli builds an embeddable xconfig command tree without
// depending on any keychain implementation or file decoder.
package urfavecli

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/urfave/cli/v3"
)

var ErrUsage = errors.New("invalid arguments; see command help")

type Entry struct {
	Key     string
	Updated time.Time
}
type Runner interface {
	Init(context.Context) error
	Set(context.Context, string, string) error
	Unset(context.Context, string) error
	List(context.Context) ([]Entry, error)
	Import(context.Context, map[string]string, bool) error
	Rotate(context.Context) error
	Destroy(context.Context) error
}

// Project identifies the profile selected by Resolve.
type Project struct {
	Namespace string `json:",omitempty"`
	App       string
	Profile   string
}

type Target struct {
	Project *Project
	Runner  Runner
	Cleanup func(context.Context) error
}
type Config struct {
	// EnableGit lets Resolve infer the project and enables init's Git flags.
	EnableGit     bool
	Name          string
	Flags         []cli.Flag
	Resolve       func(context.Context, *cli.Command) (Target, error)
	ReadSecret    func(context.Context) (string, error)
	ReadFile      func(path string, keys []string) (map[string]string, error)
	Launch        func(context.Context, Runner, []string) error
	EnableDestroy bool
	Migrate       func(context.Context, Runner, bool) (any, error)
}

// Command creates a fresh tree. Only capabilities supplied by the host are shown.
func Command(cfg Config) (*cli.Command, error) {
	if cfg.Resolve == nil {
		return nil, ErrUsage
	}
	if cfg.Name == "" {
		cfg.Name = "config"
	}
	reserved := []string{"help", "h", "version", "v", "app", "namespace", "profile", "from-git", "remote", "key", "keys", "from", "dry-run", "overwrite", "direct", "yes"}
	for _, f := range cfg.Flags {
		if f == nil {
			return nil, ErrUsage
		}
		for _, n := range f.Names() {
			if slices.Contains(reserved, n) {
				return nil, ErrUsage
			}
			reserved = append(reserved, n)
		}
	}
	safeUsage := func(context.Context, *cli.Command, error, bool) error { return ErrUsage }
	root := &cli.Command{OnUsageError: safeUsage, Name: cfg.Name, Usage: "Manage encrypted local configuration", Suggest: false}
	appSource, namespaceSource := cli.EnvVars("XCONFIG_APP"), cli.EnvVars("XCONFIG_NAMESPACE")
	// A supervisor sets these for runtime clients. They must not be mistaken
	// for manual CLI overrides when a developer changes directories.
	if cfg.EnableGit && os.Getenv("XCONFIG_SESSION") != "" {
		appSource, namespaceSource = cli.EnvVars(), cli.EnvVars()
	}
	add := func(name, usage string, extra ...cli.Flag) {
		flags := []cli.Flag{
			&cli.StringFlag{Name: "namespace", Sources: namespaceSource, Usage: "Project namespace, including nested groups"},
			&cli.StringFlag{Name: "app", Required: !cfg.EnableGit, Sources: appSource, Usage: "Application identifier"},
			&cli.StringFlag{Name: "profile", Value: "local", Sources: cli.EnvVars("XCONFIG_PROFILE"), Usage: "Local profile"},
		}
		flags = append(flags, cfg.Flags...)
		root.Commands = append(root.Commands, &cli.Command{OnUsageError: safeUsage, Name: name, Usage: usage, Flags: append(flags, extra...), Action: action(cfg, name)})
	}
	key := func() cli.Flag { return &cli.StringFlag{Name: "key", Required: true, Usage: "Entry name"} }
	initFlags := []cli.Flag{
		&cli.BoolFlag{Name: "direct", Usage: "Allow unsupervised runtime access to this profile"},
		&cli.BoolFlag{Name: "dry-run", Usage: "Show the resolved profile without writing"},
	}
	if cfg.EnableGit {
		initFlags = append(initFlags, &cli.BoolFlag{Name: "from-git", Usage: "Bind this checkout to its current Git fetch URL"},
			&cli.StringFlag{Name: "remote", Value: "origin", Usage: "Use this Git remote for initialization"})
	}
	add("init", "Create a profile and its encryption key", initFlags...)
	add("list", "List entry names and timestamps")
	add("status", "Check access and report the entry count")
	if cfg.ReadSecret != nil {
		add("set", "Read a value from the terminal", key())
	}
	add("unset", "Remove an entry", key())
	if cfg.ReadFile != nil {
		add("import", "Import YAML, JSON or dotenv",
			&cli.StringFlag{Name: "from", Required: true, Usage: "Source path"},
			&cli.StringSliceFlag{Name: "keys", Usage: "Comma-separated names to include"},
			&cli.BoolFlag{Name: "dry-run", Usage: "List selected names without writing"},
			&cli.BoolFlag{Name: "overwrite", Usage: "Replace existing keys"})
	}
	if cfg.Migrate != nil {
		add("migrate", "Upgrade a local session profile", &cli.BoolFlag{Name: "dry-run", Usage: "Inspect the format without unlocking"})
	}
	add("rotate", "Replace the encryption key")
	if cfg.EnableDestroy {
		add("destroy", "Delete the profile and key", &cli.BoolFlag{Name: "yes", Usage: "Confirm destruction"})
	}
	if cfg.Launch != nil {
		add("shell", "Start a trusted shell")
		add("run", "Run a trusted command after --")
	}
	return root, nil
}

func action(cfg Config, name string) cli.ActionFunc {
	return func(ctx context.Context, c *cli.Command) (err error) {
		args := c.Args().Slice()
		if name == "run" && len(args) == 0 || name != "run" && len(args) != 0 || name == "destroy" && !c.Bool("yes") {
			return ErrUsage
		}
		write := func(v any) error {
			enc := jsontext.NewEncoder(c.Root().Writer, jsontext.EscapeForHTML(true), jsontext.EscapeForJS(true))
			return json.MarshalEncode(enc, v, json.FormatNilSliceAsNull(true))
		}
		var fields map[string]string
		if name == "import" && c.Bool("dry-run") {
			fields, err = cfg.ReadFile(c.String("from"), c.StringSlice("keys"))
			if err != nil {
				return err
			}
			return write(slices.Sorted(maps.Keys(fields)))
		}
		t, err := cfg.Resolve(ctx, c)
		if t.Cleanup != nil {
			defer func() {
				cc, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				defer cancel()
				err = errors.Join(err, t.Cleanup(cc))
			}()
		}
		if err != nil {
			return err
		}
		r := t.Runner
		if r == nil {
			return ErrUsage
		}
		id := Project{Namespace: c.String("namespace"), App: c.String("app"), Profile: c.String("profile")}
		if t.Project != nil {
			id = *t.Project
		}
		switch name {
		case "init":
			if c.Bool("dry-run") {
				return write(id)
			}
			err = r.Init(ctx)
			if err == nil && id.Namespace != "" {
				return write(struct {
					Operation string
					OK        bool
					Project
				}{name, true, id})
			}
		case "set":
			val, e := cfg.ReadSecret(ctx)
			if e != nil {
				return e
			}
			err = r.Set(ctx, c.String("key"), val)
		case "unset":
			err = r.Unset(ctx, c.String("key"))
		case "import":
			fields, err = cfg.ReadFile(c.String("from"), c.StringSlice("keys"))
			if err == nil {
				err = r.Import(ctx, fields, c.Bool("overwrite"))
			}
		case "list", "status":
			entries, e := r.List(ctx)
			if e != nil {
				return e
			}
			if name == "list" {
				return write(entries)
			}
			return write(struct {
				Project
				Count int
			}{id, len(entries)})
		case "run", "shell":
			return cfg.Launch(ctx, r, args)
		case "migrate":
			result, e := cfg.Migrate(ctx, r, c.Bool("dry-run"))
			if e != nil {
				return e
			}
			return write(result)
		case "rotate":
			err = r.Rotate(ctx)
		case "destroy":
			err = r.Destroy(ctx)
		}
		if err != nil {
			return err
		}
		return write(struct {
			Operation string
			OK        bool
		}{name, true})
	}
}
