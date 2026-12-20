//go:build darwin

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQuotePathEscapesTerminalControlCharacters(t *testing.T) {
	t.Parallel()
	got := quotePath("safe\n\x1b[31munsafe")
	want := `"safe\n\x1b[31munsafe"`
	if got != want {
		t.Fatalf("quotePath() = %q, want %q", got, want)
	}
}

func TestTerminalErrorEscapingPrimitive(t *testing.T) {
	t.Parallel()
	got := terminalSafe("unsafe\n\x1b[31m")
	want := `unsafe\n\x1b[31m`
	if got != want {
		t.Fatalf("escaped message = %q, want %q", got, want)
	}
}

func TestRunScanJSON(t *testing.T) {
	t.Parallel()
	root, empty := t.TempDir(), t.TempDir()
	for _, name := range []string{"b-empty", "a-empty"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	roots := []string{root, empty}
	var stdout, stderr bytes.Buffer
	args := append([]string{"-json", "-top=1", "-workers=2"}, roots...)
	if err := runScan(args, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if stderr.Len() != 0 {
		t.Errorf("JSON scan wrote progress to stderr: %q", stderr.String())
	}

	var report scanOutput
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse(time.RFC3339, report.GeneratedAt); err != nil {
		t.Errorf("generated_at = %q: %v", report.GeneratedAt, err)
	}
	if len(report.Results) != len(roots) {
		t.Fatalf("got %d results, want %d", len(report.Results), len(roots))
	}
	for i, root := range roots {
		canonical, err := filepath.EvalSymlinks(root)
		if err != nil {
			t.Fatal(err)
		}
		if report.Results[i].Path != canonical {
			t.Errorf("result %d path = %q, want %q", i, report.Results[i].Path, canonical)
		}
	}
	first, second := report.Results[0], report.Results[1]
	if first.Files != 2 || len(first.Top) != 1 || filepath.Base(first.Top[0].Path) != "a-empty" {
		t.Errorf("expected two files and a single top entry chosen by path on an allocation tie: %+v", first)
	}
	if second.Files != 0 || second.Directories != 1 || len(second.Top) != 0 {
		t.Errorf("unexpected empty-directory result: %+v", second)
	}
}

func TestRunScanTextEscapesPaths(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	name := "line\n\x1b[31m"
	if err := os.WriteFile(filepath.Join(root, name), []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := runScan([]string{root}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "Scanning "+quotePath(root)) {
		t.Errorf("missing progress message: %q", stderr.String())
	}
	if text := stdout.String(); !strings.Contains(text, `line\n\x1b[31m`) || strings.ContainsRune(text, '\x1b') {
		t.Errorf("expected escaped filename in report: %q", text)
	}
}

func TestRunScanRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "no paths", want: "at least one PATH"},
		{name: "negative top", args: []string{"-top=-1", root}, want: "-top must be zero or greater"},
		{name: "invalid workers", args: []string{"-workers=129", root}, want: "-workers must be between 1 and 128"},
		{name: "unknown flag", args: []string{"-unknown", root}, want: "flag provided but not defined"},
		{name: "missing second path", args: []string{root, filepath.Join(root, "missing")}, want: "no such file or directory"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var stdout bytes.Buffer
			args := append([]string{"-json"}, test.args...)
			if err := runScan(args, &stdout, io.Discard); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("runScan(%q) error = %v, want %q", args, err, test.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("failed scan emitted output: %q", stdout.String())
			}
		})
	}
}
