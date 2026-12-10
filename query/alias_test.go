// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package query

import (
	"errors"
	"strings"
	"testing"

	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/config"
)

type aliasStep struct {
	line string
	want string
}

func runAliasSteps(t *testing.T, engine *Engine, steps []aliasStep) {
	t.Helper()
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

func TestAliases(t *testing.T) {
	tests := []struct {
		name  string
		steps []aliasStep
	}{
		{"stands for a key in every key command", []aliasStep{
			{`ALIAS me "user:42"`, "OK"},
			{"PUT $me hello", "OK"},
			{"GET user:42", `"hello"`},
			{"GET $me", `"hello"`},
			{"GET me", "NOT FOUND"},
			{"DEL $me", "DELETED"},
			{"GET user:42", "NOT FOUND"},
			{"ALIASES", `"me" = "user:42"`},
		}},
		{"stands for a value", []aliasStep{
			{`ALIAS greeting "hello world"`, "OK"},
			{"PUT a $greeting", "OK"},
			{"GET a", `"hello world"`},
		}},
		{"resolves several aliases in one command", []aliasStep{
			{"PUT b 2", "OK"},
			{"ALIAS from a", "OK"},
			{"ALIAS to c", "OK"},
			{"GETRANGE $from $to", "\"b\" = \"2\"\nCount: 1"},
		}},
		{"name with spaces", []aliasStep{
			{`ALIAS "x y z" a`, "OK"},
			{`PUT $"x y z" 1`, "OK"},
			{"GET a", `"1"`},
			{`GET $'x y z'`, `"1"`},
			{`UNALIAS "x y z"`, "DELETED"},
		}},
		{"quoted dollar is an ordinary key", []aliasStep{
			{"ALIAS me a", "OK"},
			{`PUT "$me" literal`, "OK"},
			{"GET a", "NOT FOUND"},
			{`GET "$me"`, `"literal"`},
		}},
		{"names are case sensitive", []aliasStep{
			{"ALIAS me a", "OK"},
			{"ALIAS ME b", "OK"},
			{"PUT $me 1", "OK"},
			{"GET a", `"1"`},
			{"GET b", "NOT FOUND"},
		}},
		{"can be pointed at another key", []aliasStep{
			{"ALIAS me a", "OK"},
			{"PUT $me 1", "OK"},
			{"ALIAS me b", "OK"},
			{"GET $me", "NOT FOUND"},
			{"GET a", `"1"`},
			{"ALIASES", `"me" = "b"`},
		}},
		{"target is not resolved again", []aliasStep{
			{"ALIAS other a", "OK"},
			{`ALIAS me "$other"`, "OK"},
			{"PUT $me 1", "OK"},
			{"GET a", "NOT FOUND"},
			{`GET "$other"`, `"1"`},
		}},
		{"removing an alias keeps the key it points to", []aliasStep{
			{"ALIAS me a", "OK"},
			{"PUT $me 1", "OK"},
			{"UNALIAS me", "DELETED"},
			{"UNALIAS me", "NOT FOUND"},
			{"GET a", `"1"`},
			{"ALIASES", "NO ALIASES"},
		}},
		{"list is sorted and contains only aliases", []aliasStep{
			{"ALIASES", "NO ALIASES"},
			{"PUT A 1", "OK"},
			{"PUT z 1", "OK"},
			{"ALIAS b 2", "OK"},
			{"ALIAS a 1", "OK"},
			{`ALIAS "c d" 3`, "OK"},
			{"ALIASES", "\"a\" = \"1\"\n\"b\" = \"2\"\n\"c d\" = \"3\""},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			engine, _ := newCommandTestEngine(t)
			runAliasSteps(t, engine, tt.steps)
		})
	}
}

func TestAliasErrors(t *testing.T) {
	tests := []struct {
		line     string
		wantText string
	}{
		{"GET $nope", `unknown alias "nope"`},
		{"PUT $nope 1", `unknown alias "nope"`},
		{"PUT price $5", `unknown alias "5"`},
		{`GET $""`, `unknown alias ""`},
		{`ALIAS "" a`, "name must not be empty"},
		{`ALIAS me ""`, "target must not be empty"},
		{`UNALIAS ""`, "name must not be empty"},
	}

	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			engine, _ := newCommandTestEngine(t)
			_, err := engine.Execute(tt.line)
			if err == nil || !strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("Execute(%q) error = %v, want it to contain %q", tt.line, err, tt.wantText)
			}
		})
	}
}

func TestAliasWrongArgsCountShowsUsage(t *testing.T) {
	tests := []struct {
		line      string
		wantUsage string
	}{
		{"ALIAS me", "(usage: ALIAS <name> <target>)"},
		{"UNALIAS", "(usage: UNALIAS <name>)"},
		{"ALIASES me", "(usage: ALIASES)"},
	}

	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			engine, _ := newCommandTestEngine(t)
			_, err := engine.Execute(tt.line)
			if !errors.Is(err, ErrWrongArgsCount) || !strings.Contains(err.Error(), tt.wantUsage) {
				t.Fatalf("Execute(%q) error = %v, want ErrWrongArgsCount with %q", tt.line, err, tt.wantUsage)
			}
		})
	}
}

func TestAliasCannotNameACommand(t *testing.T) {
	engine, _ := newCommandTestEngine(t)
	runAliasSteps(t, engine, []aliasStep{{"ALIAS get a", "OK"}})

	if _, err := engine.Execute("$get a"); !errors.Is(err, ErrSyntax) {
		t.Fatalf("error = %v, want ErrSyntax", err)
	}
}

func TestAliasCommandsWrapStorageErrors(t *testing.T) {
	engine, store := newCommandTestEngine(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	for _, line := range []string{"ALIAS me a", "UNALIAS me", "ALIASES", "GET $me"} {
		if _, err := engine.Execute(line); !errors.Is(err, bplustreestore.ErrClosed) {
			t.Errorf("Execute(%q) error = %v, want bplustreestore.ErrClosed", line, err)
		}
	}
}

func TestAliasWithoutStorageReturnsError(t *testing.T) {
	engine := NewConfigurationEngine(config.NewManager(config.StageBeforeCreate))
	_, err := engine.Execute("CONFSET PAGESIZE $size")
	if err == nil || !strings.Contains(err.Error(), "aliases are not available") {
		t.Fatalf("error = %v, want aliases not available", err)
	}
}
