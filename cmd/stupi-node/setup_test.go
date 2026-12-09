package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/config"
	"github.com/arnasmat/stupi-db/server"
)

func TestPrepareDatabaseCreation(t *testing.T) {
	for _, test := range []struct {
		name          string
		input         string
		configFile    string
		flagPageSize  uint32
		interactive   bool
		emptyDir      bool
		existingDB    bool
		wantStart     bool
		wantPageSize  uint32
		wantOutput    []string
		wantNoOutput  bool
		wantSavedSize uint32
	}{
		{
			name: "interactive defaults", input: "y\nCREATE\n", interactive: true,
			wantStart: true, wantPageSize: 8192,
			wantOutput: []string{"Create it? [y/N]", "Configure new database:", "PAGESIZE=8192", "create> "},
		},
		{
			name: "empty mounted directory", input: "yes\nCREATE", interactive: true, emptyDir: true,
			wantStart: true, wantPageSize: 8192, wantOutput: []string{"create> "},
		},
		{
			name: "configured default", input: "y\nCONFGET pagesize\nCREATE\n", interactive: true,
			configFile: "PAGESIZE=16384\n", wantStart: true, wantPageSize: 16384,
			wantOutput: []string{"PAGESIZE=16384", "create> 16384\n"},
		},
		{
			name: "flag overrides config initially", input: "y\nCONFGET PAGESIZE\nCREATE\n", interactive: true,
			configFile: "PAGESIZE=16384\n", flagPageSize: 4096,
			wantStart: true, wantPageSize: 4096, wantOutput: []string{"PAGESIZE=4096", "create> 4096\n"},
		},
		{
			name: "setup edit overrides initial flag", input: "Y\nconfset pagesize 16384\nCONF\nconfget pagesize\ncreate\n",
			interactive: true, flagPageSize: 4096, wantStart: true, wantPageSize: 16384, wantSavedSize: 16384,
			wantOutput: []string{"PAGESIZE=4096", "OK", "PAGESIZE=16384", "create> 16384\n"},
		},
		{
			name: "invalid commands allow correction", interactive: true,
			input:     "y\n\nHELP\nCONFGET\nCONFSET\nCONFLIST extra\nCREATE extra\nBOGUS\nCONFGET unknown\nCONFSET unknown value\nCONFSET PAGESIZE 3000\nCONFSET PAGESIZE 4096\nCREATE\n",
			wantStart: true, wantPageSize: 4096, wantSavedSize: 4096,
			wantOutput: []string{"CONFGET <setting>", "usage: CONFGET", "usage: CONFSET", "usage: CONFLIST", "usage: CREATE", `unknown creation command "BOGUS"`, "NOT FOUND", "error:", "OK"},
		},
		{
			name: "invalid config can be corrected", interactive: true, configFile: "PAGESIZE=3000\n",
			input:     "y\nCREATE\nCONFSET PAGESIZE 4096\nCREATE\n",
			wantStart: true, wantPageSize: 4096, wantSavedSize: 4096, wantOutput: []string{"error:", "OK"},
		},
		{name: "decline", input: "n\n", interactive: true, wantOutput: []string{"Create it?"}},
		{name: "empty confirmation", input: "\n", interactive: true, wantOutput: []string{"Create it?"}},
		{name: "confirmation EOF", interactive: true, wantOutput: []string{"Create it?"}},
		{name: "cancel", input: "y\nCANCEL\n", interactive: true, wantOutput: []string{"create> "}},
		{name: "setup EOF", input: "y\n", interactive: true, wantOutput: []string{"create> "}},
		{name: "blank setup EOF", input: "y\n ", interactive: true, wantOutput: []string{"create> "}},
		{name: "incomplete command EOF", input: "y\nCONFGET", interactive: true, wantOutput: []string{"usage: CONFGET"}},
		{name: "noninteractive new database", input: "y\nCREATE\n", wantStart: true, wantNoOutput: true},
		{
			name: "noninteractive preserves flag", flagPageSize: 4096, wantStart: true, wantPageSize: 4096,
			wantNoOutput: true,
		},
		{
			name: "existing database skips setup", interactive: true, existingDB: true,
			configFile: "PAGESIZE=invalid\n", wantStart: true, wantNoOutput: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			cfg := server.Config{Dir: "data", PageSize: test.flagPageSize}
			if test.configFile != "" {
				if err := os.WriteFile("stupi.conf", []byte(test.configFile), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if test.emptyDir {
				if err := os.Mkdir(cfg.Dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if test.existingDB {
				store, err := bplustreestore.Create(cfg.Dir, 4096)
				if err != nil {
					t.Fatal(err)
				}
				if err := store.Close(); err != nil {
					t.Fatal(err)
				}
			}

			input := strings.NewReader(test.input)
			var out bytes.Buffer
			start, err := prepareDatabaseCreation(input, &out, &cfg, test.interactive)
			if err != nil || start != test.wantStart || cfg.PageSize != test.wantPageSize {
				t.Fatalf("prepareDatabaseCreation = (%t, %v), page size %d; want (%t, nil), page size %d\n%s", start, err, cfg.PageSize, test.wantStart, test.wantPageSize, &out)
			}
			for _, want := range test.wantOutput {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output missing %q:\n%s", want, &out)
				}
			}
			if test.wantNoOutput && (out.Len() != 0 || input.Len() != len(test.input)) {
				t.Fatalf("skipped setup read input or wrote output: %q", &out)
			}
			if !test.existingDB {
				if _, err := os.Stat(filepath.Join(cfg.Dir, "tree.db")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("setup created database before server startup: %v", err)
				}
			}
			if test.wantSavedSize != 0 {
				size, err := config.PageSize()
				if err != nil || size != test.wantSavedSize {
					t.Fatalf("saved page size = (%d, %v), want %d", size, err, test.wantSavedSize)
				}
			}
		})
	}
}

func TestConfiguredDatabaseStartsAndReopensWithoutSetup(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := server.Config{Dir: "data", Listen: "127.0.0.1:0"}
	start, err := prepareDatabaseCreation(strings.NewReader("y\nCONFSET PAGESIZE 16384\nCREATE\n"), io.Discard, &cfg, true)
	if err != nil || !start {
		t.Fatalf("prepareDatabaseCreation = (%t, %v)", start, err)
	}
	node, err := server.Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := node.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := bplustreestore.Open(cfg.Dir)
	if err != nil {
		t.Fatal(err)
	}
	size, err := store.PageSize()
	if closeErr := store.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil || size != 16384 {
		t.Fatalf("database page size = (%d, %v), want 16384", size, err)
	}
	var out bytes.Buffer
	start, err = prepareDatabaseCreation(setupErrorReader{}, &out, &cfg, true)
	if err != nil || !start || out.Len() != 0 {
		t.Fatalf("reopen setup = (%t, %v), output %q", start, err, &out)
	}
	node, err = server.Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := node.Close(); err != nil {
		t.Fatal(err)
	}
}

var errSetupIO = errors.New("setup I/O failure")

type setupErrorReader struct{}

func (setupErrorReader) Read([]byte) (int, error) { return 0, errSetupIO }

type setupErrorWriter struct {
	writesBeforeFailure int
}

func (writer *setupErrorWriter) Write(data []byte) (int, error) {
	if writer.writesBeforeFailure == 0 {
		return 0, errSetupIO
	}
	writer.writesBeforeFailure--
	return len(data), nil
}

func TestSetupPropagatesIOErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, input := range []io.Reader{
		setupErrorReader{},
		io.MultiReader(strings.NewReader("y\n"), setupErrorReader{}),
	} {
		cfg := server.Config{Dir: "data"}
		if start, err := prepareDatabaseCreation(input, io.Discard, &cfg, true); start || !errors.Is(err, errSetupIO) {
			t.Fatalf("input failure = (%t, %v)", start, err)
		}
	}
	for writes := 0; writes <= 4; writes++ {
		cfg := server.Config{Dir: "data"}
		out := &setupErrorWriter{writesBeforeFailure: writes}
		start, err := prepareDatabaseCreation(strings.NewReader("y\nCONFGET PAGESIZE\nCREATE\n"), out, &cfg, true)
		if start || !errors.Is(err, errSetupIO) {
			t.Fatalf("output failure after %d writes = (%t, %v)", writes, start, err)
		}
	}
}

func TestSetupRejectsInvalidDatabasePath(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("not-a-directory", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := server.Config{Dir: "not-a-directory"}
	if start, err := prepareDatabaseCreation(strings.NewReader("y\nCREATE\n"), io.Discard, &cfg, true); start || err == nil {
		t.Fatalf("invalid database path = (%t, %v)", start, err)
	}
}
