// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package query

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/replicated"
	"github.com/arnasmat/stupi-db/wal"
)

func newCommandTestEngine(t *testing.T) (*Engine, *bplustreestore.Store) {
	t.Helper()
	t.Chdir(t.TempDir())
	dir := t.TempDir()
	store, err := bplustreestore.Create(dir, 8192)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil && !errors.Is(err, bplustreestore.ErrClosed) {
			t.Error(err)
		}
	})
	log, _, err := wal.Open(filepath.Join(dir, "wal.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	replica, err := replicated.NewReplica(1, "", nil, store, log, raft.NewFileStateStore(filepath.Join(dir, "raft-state.json")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tickUntilLeader(replica.Node()); err != nil {
		t.Fatal(err)
	}
	return NewEngine(replica), store
}

func tickUntilLeader(nodes ...*raft.Node) (*raft.Node, error) {
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	defer func() {
		cancel()
		running.Wait()
	}()
	ticks := make([]chan time.Time, len(nodes))
	for i, node := range nodes {
		ticks[i] = make(chan time.Time)
		running.Go(func() { node.Run(ctx, ticks[i]) })
	}
	for range 1000 {
		for i, node := range nodes {
			if node.Status().IsLeader {
				return node, nil
			}
			ticks[i] <- time.Time{}
		}
	}
	return nil, errors.New("no node became leader")
}

func executeCommand(t *testing.T, engine *Engine, line string) string {
	t.Helper()
	output, err := engine.Execute(line)
	if err != nil {
		t.Fatalf("Execute(%q): %v", line, err)
	}
	return output
}

func cursorArgument(t *testing.T, output string) string {
	t.Helper()
	_, argument, found := strings.Cut(output, "\nCursor: ")
	if !found {
		t.Fatalf("missing cursor in %q", output)
	}
	return argument
}

func TestGetRangeCommand(t *testing.T) {
	engine, _ := newCommandTestEngine(t)
	for _, key := range []string{"a", "b", "c", "d"} {
		executeCommand(t, engine, fmt.Sprintf("PUT %s %s", key, key))
	}
	if got := executeCommand(t, engine, "getrange b c"); got != "\"b\" = \"b\"\n\"c\" = \"c\"\nCount: 2" {
		t.Fatalf("inclusive range output = %q", got)
	}
	if got := executeCommand(t, engine, "GETRANGE z a"); got != "Count: 0" {
		t.Fatalf("empty range output = %q", got)
	}
}

func TestTraverseAndContinueCommands(t *testing.T) {
	engine, _ := newCommandTestEngine(t)
	for _, key := range []string{"a", "b", "c"} {
		executeCommand(t, engine, fmt.Sprintf("PUT %s %s", key, key))
	}
	first := executeCommand(t, engine, `TRAVERSE "" 2`)
	want := "\"a\" = \"a\"\n\"b\" = \"b\"\nCount: 2\nHasMore: true\nCursor: \"Cursor(2;1;b)\""
	if first != want {
		t.Fatalf("first result = %q, want %q", first, want)
	}
	last := executeCommand(t, engine, "CONTINUE "+cursorArgument(t, first))
	want = "\"c\" = \"c\"\nCount: 1\nHasMore: false\nCursor: \"Cursor(2;1;c)\""
	if last != want {
		t.Fatalf("final result = %q, want %q", last, want)
	}
	empty := executeCommand(t, engine, "CONTINUE "+cursorArgument(t, last))
	want = "Count: 0\nHasMore: false\nCursor: \"Cursor(2;1;c)\""
	if empty != want {
		t.Fatalf("exhausted result = %q, want %q", empty, want)
	}
	executeCommand(t, engine, "PUT d d")
	resumed := executeCommand(t, engine, "CONTINUE "+cursorArgument(t, empty))
	if !strings.HasPrefix(resumed, "\"d\" = \"d\"\nCount: 1\nHasMore: false") {
		t.Fatalf("resume after insertion = %q", resumed)
	}
}

func TestCursorCommandsPreserveArbitraryKeys(t *testing.T) {
	for _, key := range []string{"", "space key", "a;)(", "quote\"'\\", "\x00\n\r\t\xff", "猫"} {
		t.Run(strconv.Quote(key), func(t *testing.T) {
			engine, _ := newCommandTestEngine(t)
			executeCommand(t, engine, "PUT "+strconv.Quote(key)+` "value"`)
			executeCommand(t, engine, "PUT "+strconv.Quote(key+"z")+` "next"`)
			first := executeCommand(t, engine, "TRAVERSE "+strconv.Quote(key)+" 1")
			argument := cursorArgument(t, first)
			token, err := strconv.Unquote(argument)
			if err != nil {
				t.Fatal(err)
			}
			cursor, err := bplustree.Deserialize(token)
			if err != nil || cursor.PageSize != 1 || string(cursor.LastReturnedKey) != key {
				t.Fatalf("cursor = (%+v, %v), want key %q", cursor, err, key)
			}
			next := executeCommand(t, engine, "CONTINUE "+argument)
			if !strings.HasPrefix(next, strconv.Quote(key+"z")+" = \"next\"\nCount: 1\nHasMore: false") {
				t.Fatalf("continuation output = %q", next)
			}
		})
	}
}

func TestEmptyTraverseCommand(t *testing.T) {
	engine, _ := newCommandTestEngine(t)
	got := executeCommand(t, engine, `TRAVERSE "" 3`)
	if got != "Count: 0\nHasMore: false\nCursor: \"\"" {
		t.Fatalf("empty traversal = %q", got)
	}
}

func TestConfigCommandsOnlyExposeSettingsForCurrentStage(t *testing.T) {
	engine, _ := newCommandTestEngine(t)
	if got := executeCommand(t, engine, "CONFLIST"); got != "PRETTYPRINT=false\tPrint valid UTF-8 GET values as literal terminal text instead of quoted strings" {
		t.Fatalf("runtime config list = %q", got)
	}
	if got := executeCommand(t, engine, "CONFGET pagesize"); got != "8192" {
		t.Fatalf("persisted page size = %q, want 8192", got)
	}
	if got := executeCommand(t, engine, "CONFGET prettyprint"); got != "false" {
		t.Fatalf("default pretty-print setting = %q, want false", got)
	}
	if got := executeCommand(t, engine, "CONFSET pagesize 16384"); got != "NOT FOUND" {
		t.Fatalf("runtime CONFSET for create-only setting = %q", got)
	}
	if got := executeCommand(t, engine, "CONFSET prettyprint true"); got != "" {
		t.Fatalf("runtime CONFSET prettyprint = %q, want empty response", got)
	}
	if got := executeCommand(t, engine, "CONFGET prettyprint"); got != "true" {
		t.Fatalf("configured pretty-print setting = %q, want true", got)
	}
}

func TestCommandValidation(t *testing.T) {
	engine, store := newCommandTestEngine(t)
	for _, test := range []struct {
		line string
		err  error
	}{
		{line: "GETRANGE a", err: ErrWrongArgsCount},
		{line: "TRAVERSE a", err: ErrWrongArgsCount},
		{line: "CONTINUE", err: ErrWrongArgsCount},
		{line: "TRAVERSE a 0", err: bplustree.ErrInvalidPageSize},
		{line: "TRAVERSE a -1", err: bplustree.ErrInvalidPageSize},
		{line: "TRAVERSE a huge", err: bplustree.ErrInvalidPageSize},
		{line: "TRAVERSE a 999999999999999999999999", err: bplustree.ErrInvalidPageSize},
		{line: `CONTINUE "invalid"`, err: bplustree.ErrWrongCursorFormat},
		{line: `CONTINUE "Cursor(0;1;a)"`, err: bplustree.ErrWrongCursorFormat},
		{line: `CONTINUE "\q"`, err: ErrSyntax},
		{line: `CONTINUE "unterminated`, err: ErrSyntax},
	} {
		t.Run(test.line, func(t *testing.T) {
			_, err := engine.Execute(test.line)
			if !errors.Is(err, test.err) {
				t.Fatalf("error = %v, want %v", err, test.err)
			}
		})
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"GETRANGE a z", "TRAVERSE a 2", `CONTINUE "Cursor(2;1;a)"`, "CONFGET PAGESIZE"} {
		if _, err := engine.Execute(line); !errors.Is(err, bplustreestore.ErrClosed) {
			t.Fatalf("closed DB Execute(%q): %v", line, err)
		}
	}
}

func TestExistingCommandsAndQuotes(t *testing.T) {
	engine, _ := newCommandTestEngine(t)
	if got := executeCommand(t, engine, `PUT 'single key' 'it\'s \\ fine'`); got != "OK" {
		t.Fatal(got)
	}
	if got := executeCommand(t, engine, `GET "single key"`); got != strconv.Quote("it's \\ fine") {
		t.Fatalf("single quote output = %q", got)
	}
	if got := executeCommand(t, engine, `DEL "single key"`); got != "DELETED" {
		t.Fatal(got)
	}
	if got := executeCommand(t, engine, `GET "single key"`); got != "NOT FOUND" {
		t.Fatal(got)
	}
}

func TestGetPrettyPrintUsesTerminalText(t *testing.T) {
	engine, _ := newCommandTestEngine(t)
	executeCommand(t, engine, "CONFSET prettyprint true")
	executeCommand(t, engine, `PUT slide "first\nsecond\tthird"`)
	if got := executeCommand(t, engine, "GET slide"); got != "first\nsecond\tthird" {
		t.Fatalf("pretty GET output = %q, want literal newline and tab", got)
	}

	executeCommand(t, engine, "CONFSET prettyprint false")
	if got := executeCommand(t, engine, "GET slide"); got != `"first\nsecond\tthird"` {
		t.Fatalf("quoted GET output = %q, want escaped newline and tab", got)
	}
}

func TestFormatGetValue(t *testing.T) {
	for _, test := range []struct {
		name        string
		value       []byte
		prettyPrint bool
		want        string
	}{
		{name: "quoted default", value: []byte("line one\nline two"), want: `"line one\nline two"`},
		{name: "pretty terminal text", value: []byte("line one\nline two\tend"), prettyPrint: true, want: "line one\nline two\tend"},
		{name: "invalid UTF-8 remains quoted", value: []byte{0xff}, prettyPrint: true, want: `"\xff"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := formatGetValue(test.value, test.prettyPrint); got != test.want {
				t.Fatalf("formatGetValue() = %q, want %q", got, test.want)
			}
		})
	}
}
