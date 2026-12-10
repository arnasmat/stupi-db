// VIBECODED TESTS BY AI

package query

import (
	"errors"
	"strings"
	"testing"

	"github.com/arnasmat/stupi-db/bplustreestore"
)

func TestEngineCommands(t *testing.T) {
	engine, _ := newCommandTestEngine(t)

	steps := []struct {
		line string
		want string
	}{
		{"GET a", "NOT FOUND"},
		{"CLEAR", "\033[2J\033[H"},
		{"PUT a 1", "OK"},
		{"GET a", `"1"`},
		{"get a", `"1"`},
		{`PUT a "hello world"`, "OK"},
		{"GET a", `"hello world"`},
		{`PUT a "say \"hi\""`, "OK"},
		{"GET a", `"say \"hi\""`},
		{"DEL a", "DELETED"},
		{"DEL a", "NOT FOUND"},
		{"GET a", "NOT FOUND"},
		{"", ""},
		{"   ", ""},
	}

	for _, step := range steps {
		got, err := engine.Execute(step.line)
		if err != nil {
			t.Fatalf("Execute(%q) error: %v", step.line, err)
		}
		if got != step.want {
			t.Fatalf("Execute(%q) = %q, want %q", step.line, got, step.want)
		}
	}
}

func TestEngineErrors(t *testing.T) {
	tests := []struct {
		line    string
		wantErr error
	}{
		{"FOO a", ErrUnknownCommand},
		{"GET", ErrWrongArgsCount},
		{"GET a b", ErrWrongArgsCount},
		{"PUT a", ErrWrongArgsCount},
		{"DEL", ErrWrongArgsCount},
		{`GET "a`, ErrSyntax},
		{`"GET" a`, ErrSyntax},
		{"GET a;", ErrSyntax},
	}

	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			engine, _ := newCommandTestEngine(t)
			_, err := engine.Execute(tt.line)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Execute(%q) error = %v, want %v", tt.line, err, tt.wantErr)
			}
		})
	}
}

func TestEngineWrapsStorageErrors(t *testing.T) {
	engine, store := newCommandTestEngine(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		line       string
		wantPrefix string
	}{
		{"GET a", "get: "},
		{"PUT a 1", "put: "},
		{"DEL a", "del: "},
	}

	for _, tt := range tests {
		_, err := engine.Execute(tt.line)
		if !errors.Is(err, bplustreestore.ErrClosed) {
			t.Fatalf("Execute(%q) error = %v, want bplustreestore.ErrClosed", tt.line, err)
		}
		if !strings.HasPrefix(err.Error(), tt.wantPrefix) {
			t.Fatalf("Execute(%q) error = %q, want prefix %q", tt.line, err, tt.wantPrefix)
		}
	}
}
