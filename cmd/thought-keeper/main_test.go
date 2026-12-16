package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/TheFranconianCoder/thought-keeper/internal/version"
)

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(normalizeFlags(args))
	err := root.Execute()
	return out.String(), err
}

func TestVersionCommand(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}, {"-version"}} {
		out, err := execute(t, args...)
		if err != nil {
			t.Fatalf("%v failed: %v", args, err)
		}
		if strings.TrimSpace(out) != version.Full() {
			t.Fatalf("%v output = %q, want %q", args, out, version.Full())
		}
	}
}

func TestNewID(t *testing.T) {
	out, err := execute(t, "new-id")
	if err != nil {
		t.Fatalf("new-id failed: %v", err)
	}
	if got := strings.TrimSpace(out); len(got) != 26 {
		t.Fatalf("new-id = %q, want 26-character ULID", got)
	}
}

func TestCommandTree(t *testing.T) {
	root := newRootCmd()
	want := map[string]bool{
		"app": true, "open": true, "status": true, "add": true, "attach": true,
		"refetch": true, "sources": true, "tree": true, "atoms": true, "claim-topics": true,
		"distill": true, "run": true, "cluster": true, "models": true, "search": true,
		"query": true, "lint": true, "coarsen": true, "reset": true, "reindex": true,
		"rebuild-trees": true, "version": true, "new-id": true,
	}
	for _, cmd := range root.Commands() {
		delete(want, cmd.Name())
		if cmd.Name() == "completion" {
			t.Fatal("default completion command must be disabled")
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing commands: %v", want)
	}
	for alias, wantName := range map[string]string{
		"serve": "app", "doctor": "status", "list-sources": "sources", "branches": "claim-topics",
	} {
		cmd, _, err := root.Find([]string{alias})
		if err != nil || cmd.Name() != wantName {
			t.Fatalf("alias %q = %v, %v", alias, cmd, err)
		}
	}
}

func TestHelp(t *testing.T) {
	out, err := execute(t, "--help")
	if err != nil {
		t.Fatalf("help failed: %v", err)
	}
	for _, want := range []string{"claim-topics", "new-id", "version", "--config", "--log-level"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
	out, err = execute(t, "add", "--help")
	if err != nil {
		t.Fatalf("add help failed: %v", err)
	}
	for _, want := range []string{"--path", "--url", "--listing"} {
		if !strings.Contains(out, want) {
			t.Fatalf("add help missing %q:\n%s", want, out)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	if _, err := execute(t, "does-not-exist"); err == nil {
		t.Fatal("unknown command should fail")
	}
}

func TestValidationBeforeServerContact(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"add"}, "add requires --path or --url"},
		{[]string{"add", "--path", "x", "--listing", "maybe"}, "invalid --listing"},
		{[]string{"attach"}, "attach requires --file"},
		{[]string{"refetch"}, "refetch requires exactly one of --source or --url"},
		{[]string{"tree"}, "tree requires --source HASH"},
		{[]string{"reset"}, "reset requires --source HASH"},
		{[]string{"distill"}, "distill requires --source HASH"},
		{[]string{"run"}, "run requires --id ULID"},
		{[]string{"search"}, "search requires --query"},
		{[]string{"query"}, "query requires --question"},
	}
	for _, tc := range cases {
		_, err := execute(t, tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%v error = %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestNormalizeFlags(t *testing.T) {
	got := normalizeFlags([]string{"-config", "x", "--version", "-h", "--", "-config"})
	want := []string{"--config", "x", "--version", "-h", "--", "-config"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("normalizeFlags = %v, want %v", got, want)
	}
}
