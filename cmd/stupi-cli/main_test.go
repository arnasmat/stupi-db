// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLICreatesOnlyWithConfirmation(t *testing.T) {
	for _, answer := range []string{"n\n", "\n", "", "maybe\n"} {
		t.Run(answer, func(t *testing.T) {
			directory := filepath.Join(t.TempDir(), "database")
			var output bytes.Buffer
			if err := runCLI(strings.NewReader(answer), &output, directory); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output.String(), "Create it? [y/N]") {
				t.Fatalf("missing confirmation prompt: %q", output.String())
			}
			if _, err := os.Stat(directory); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("database created without confirmation: %v", err)
			}
		})
	}
}

func TestCLICommandsAndPersistence(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "database")
	var output bytes.Buffer
	if err := runCLI(strings.NewReader("yes\nPUT a first\nPUT b second\nquit\n"), &output, directory); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Create it? [y/N]") {
		t.Fatalf("missing confirmation prompt: %q", output.String())
	}

	// Reads go to any replica and followers apply a write only on the next heartbeat,
	// so read in a new session: the final heartbeat on quit brings every replica up to date.
	output.Reset()
	input := "GETRANGE a b\nTRAVERSE \"\" 1\nCONTINUE \"Cursor(1;1;a)\"\nquit\n"
	if err := runCLI(strings.NewReader(input), &output, directory); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"\"a\" = \"first\"\n\"b\" = \"second\"\nCount: 2",
		"HasMore: true\nCursor: \"Cursor(1;1;a)\"",
		"HasMore: false\nCursor: \"Cursor(1;1;b)\"",
	} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("output %q missing %q", output.String(), want)
		}
	}
	output.Reset()
	if err := runCLI(strings.NewReader("GET a\nquit\n"), &output, directory); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "Create it?") || !strings.Contains(output.String(), "\"first\"") {
		t.Fatalf("reopened database output = %q", output.String())
	}
}

func TestCLIDoesNotReplaceInvalidDatabasePath(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "database")
	if err := os.WriteFile(directory, []byte("not a database directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := runCLI(strings.NewReader("yes\n"), &output, directory); err == nil {
		t.Fatal("expected error for non-directory path")
	}
	if strings.Contains(output.String(), "Create it?") {
		t.Fatal("prompted to create over invalid path")
	}
	content, err := os.ReadFile(directory)
	if err != nil || string(content) != "not a database directory" {
		t.Fatalf("existing file changed: (%q, %v)", content, err)
	}
}
