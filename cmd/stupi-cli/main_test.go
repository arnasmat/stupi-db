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
	t.Chdir(t.TempDir())
	directory := filepath.Join(t.TempDir(), "database")
	var output bytes.Buffer
	if err := runCLI(strings.NewReader("yes\nCREATE\nPUT a first\nPUT b second\nquit\n"), &output, directory); err != nil {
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
	if info, err := os.Stat(filepath.Join(directory, "node1", "tree.db")); err != nil || info.Size() != 8192 {
		t.Fatalf("default page size = (%v, %v), want 8192 bytes", info, err)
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

func TestCLICreatesDatabaseWithConfiguredPageSize(t *testing.T) {
	t.Chdir(t.TempDir())
	directory := filepath.Join(t.TempDir(), "database")
	var output bytes.Buffer
	input := "yes\nCONFLIST\nCONFSET pagesize 16384\nCONFGET pagesize\nCREATE\nCONFGET PAGESIZE\nquit\n"
	if err := runCLI(strings.NewReader(input), &output, directory); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "PAGESIZE=8192") || !strings.Contains(output.String(), "16384") {
		t.Fatalf("pre-create config output = %q", output.String())
	}
	for _, node := range []string{"node1", "node2", "node3"} {
		info, err := os.Stat(filepath.Join(directory, node, "tree.db"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != 16384 {
			t.Fatalf("%s page size = %d, want 16384", node, info.Size())
		}
	}

	// Runtime reads must use boot metadata, not config intended for the next DB.
	if err := os.WriteFile("stupi.conf", []byte("PAGESIZE=32768\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := runCLI(strings.NewReader("CONFGET pagesize\nCONFLIST\nCONFSET pagesize 8192\nquit\n"), &output, directory); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "db> 16384\ndb> NO SETTINGS FOR THIS STAGE\ndb> NOT FOUND\ndb> "; got != want {
		t.Fatalf("reopened config output = %q, want %q", got, want)
	}
}

func TestCLICancelsBeforeCreation(t *testing.T) {
	for _, input := range []string{"yes\nCANCEL\n", "yes\n", "yes\nCONFSET PAGESIZE 16384\nCANCEL\n"} {
		t.Run(input, func(t *testing.T) {
			t.Chdir(t.TempDir())
			directory := filepath.Join(t.TempDir(), "database")
			var output bytes.Buffer
			if err := runCLI(strings.NewReader(input), &output, directory); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output.String(), "create> ") {
				t.Fatalf("missing pre-create prompt: %q", output.String())
			}
			if _, err := os.Stat(directory); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("database created after cancellation/EOF: %v", err)
			}
		})
	}
}

func TestCLIRejectsInvalidConfiguredPageSizeBeforeCreatingDatabase(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("stupi.conf", []byte("PAGESIZE=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	directory := filepath.Join(t.TempDir(), "database")
	var output bytes.Buffer
	if err := runCLI(strings.NewReader("yes\nCREATE\n"), &output, directory); err == nil {
		t.Fatal("expected invalid configured page size to fail")
	}
	if _, err := os.Stat(directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database directory exists after invalid config: %v", err)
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
