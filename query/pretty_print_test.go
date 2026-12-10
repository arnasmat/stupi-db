package query

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
)

func TestRangeCommandsRespectPrettyPrint(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(enabled), func(t *testing.T) {
			engine, _ := newCommandTestEngine(t)
			executeCommand(t, engine, "CONFSET PRETTYPRINT "+strconv.FormatBool(enabled))
			firstValue := "first\nsecond\t\x1b[32mgreen\x1b[0m"
			binaryValue := string([]byte{0xff, '\n'})
			executeCommand(t, engine, "PUT a "+strconv.Quote(firstValue))
			executeCommand(t, engine, "PUT b "+strconv.Quote(binaryValue))
			executeCommand(t, engine, `PUT c "last"`)

			firstOutput, lastOutput := strconv.Quote(firstValue), `"last"`
			if enabled {
				firstOutput, lastOutput = firstValue, "last"
			}
			wantEntries := `"a" = ` + firstOutput + "\n" + `"b" = ` + strconv.Quote(binaryValue) + "\nCount: 2"
			if got := executeCommand(t, engine, "GETRANGE a b"); got != wantEntries {
				t.Fatalf("range output = %q, want %q", got, wantEntries)
			}
			firstPage := executeCommand(t, engine, "TRAVERSE a 2")
			want := wantEntries + "\nHasMore: true\nCursor: \"Cursor(2;1;b)\""
			if firstPage != want {
				t.Fatalf("first page = %q, want %q", firstPage, want)
			}
			lastPage := executeCommand(t, engine, "CONTINUE "+cursorArgument(t, firstPage))
			want = `"c" = ` + lastOutput + "\nCount: 1\nHasMore: false\nCursor: \"Cursor(2;1;c)\""
			if lastPage != want {
				t.Fatalf("last page = %q, want %q", lastPage, want)
			}
			emptyPage := executeCommand(t, engine, "CONTINUE "+cursorArgument(t, lastPage))
			want = "Count: 0\nHasMore: false\nCursor: \"Cursor(2;1;c)\""
			if emptyPage != want {
				t.Fatalf("exhausted page = %q, want %q", emptyPage, want)
			}
			if got := executeCommand(t, engine, "GETRANGE z z"); got != "Count: 0" {
				t.Fatalf("empty range = %q", got)
			}
			if got := executeCommand(t, engine, "TRAVERSE z 1"); got != "Count: 0\nHasMore: false\nCursor: \"\"" {
				t.Fatalf("empty traversal = %q", got)
			}
		})
	}
}

func TestContinueReadsCurrentPrettyPrintSetting(t *testing.T) {
	engine, _ := newCommandTestEngine(t)
	executeCommand(t, engine, `PUT a "first\npage"`)
	executeCommand(t, engine, `PUT b "second\npage"`)
	firstPage := executeCommand(t, engine, "TRAVERSE a 1")
	if !strings.HasPrefix(firstPage, `"a" = "first\npage"`) {
		t.Fatalf("default page = %q", firstPage)
	}
	executeCommand(t, engine, "CONFSET PRETTYPRINT true")
	lastPage := executeCommand(t, engine, "CONTINUE "+cursorArgument(t, firstPage))
	if !strings.HasPrefix(lastPage, "\"b\" = second\npage\nCount: 1") {
		t.Fatalf("continuation ignored changed setting: %q", lastPage)
	}
}

func TestRangeCommandsReportInvalidPrettyPrintSetting(t *testing.T) {
	engine, _ := newCommandTestEngine(t)
	executeCommand(t, engine, "PUT a value")
	firstPage := executeCommand(t, engine, "TRAVERSE a 1")
	if err := os.WriteFile("stupi.conf", []byte("PRETTYPRINT=maybe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"GETRANGE a z", "TRAVERSE a 1", "CONTINUE " + cursorArgument(t, firstPage)} {
		if _, err := engine.Execute(command); err == nil || !strings.Contains(err.Error(), "PRETTYPRINT must be a boolean") {
			t.Fatalf("Execute(%q) error = %v, want invalid pretty-print setting", command, err)
		}
	}
}

func TestPrettyEntriesKeepKeysQuoted(t *testing.T) {
	key := []byte{'a', '\n', '\t', 0xff}
	entries := []bplustree.Entry{{Key: key, Value: []byte("line one\nline two")}}
	want := strconv.Quote(string(key)) + " = line one\nline two\nCount: 1"
	if got := formatEntries(entries, true); got != want {
		t.Fatalf("formatEntries() = %q, want %q", got, want)
	}
}
