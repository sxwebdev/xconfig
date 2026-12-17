package urfavecli

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/urfave/cli/v3"
)

type fake struct {
	Runner
	calls int
}

func TestJSONLines(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ ns, want string }{
		{"", `{"App":"api","Profile":"local"}`},
		{"host/group", `{"Namespace":"host/group","App":"api","Profile":"local"}`},
	} {
		cmd, err := Command(Config{Resolve: func(context.Context, *cli.Command) (Target, error) {
			return Target{Runner: &fake{}, Project: &Project{Namespace: tc.ns, App: "api", Profile: "local"}}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		cmd.Writer = &buf
		if err = cmd.Run(t.Context(), []string{"config", "init", "--app", "api", "--dry-run"}); err != nil {
			t.Fatal(err)
		}
		if buf.String() != tc.want+"\n" {
			t.Fatalf("unexpected CLI output %q", buf.String())
		}
	}
}

func (f *fake) Set(_ context.Context, k, v string) error {
	if k != "TOKEN" || v != "canary" {
		return ErrUsage
	}
	f.calls++
	return nil
}

func TestEmbedded(t *testing.T) {
	var buf bytes.Buffer
	f := &fake{}
	clean := 0
	cfg := Config{
		ReadSecret: func(context.Context) (string, error) { return "canary", nil },
		Resolve: func(context.Context, *cli.Command) (Target, error) {
			return Target{Runner: f, Cleanup: func(context.Context) error { clean++; return nil }}, nil
		},
	}
	command, err := Command(cfg)
	if err != nil {
		t.Fatal(err)
	}
	root := &cli.Command{Name: "service", Writer: &buf, Commands: []*cli.Command{command}}
	if err = root.Run(t.Context(), []string{"service", "config", "set", "--app", "demo", "--key", "TOKEN"}); err != nil {
		t.Fatal(err)
	}
	if clean != 1 || f.calls != 1 || bytes.Contains(buf.Bytes(), []byte("canary")) {
		t.Fatal("unsafe operation")
	}
	cfg.Flags = []cli.Flag{&cli.StringFlag{Name: "custom", Aliases: []string{"app"}}}
	if _, err = Command(cfg); !errors.Is(err, ErrUsage) {
		t.Fatal("duplicate flag")
	}
}
