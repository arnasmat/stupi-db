// VIBECODED TESTS BY AI

package query

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestLex(t *testing.T) {
	tests := []struct {
		name string
		line string
		want []token
	}{
		{name: "empty line", line: "", want: nil},
		{name: "only whitespace", line: "  \t  ", want: nil},
		{
			name: "plain words",
			line: "PUT key value",
			want: []token{{"PUT", false}, {"key", false}, {"value", false}},
		},
		{
			name: "extra spaces and tabs between words",
			line: "  GET \t  key  ",
			want: []token{{"GET", false}, {"key", false}},
		},
		{
			name: "double quotes keep spaces",
			line: `PUT k "hello world"`,
			want: []token{{"PUT", false}, {"k", false}, {"hello world", true}},
		},
		{
			name: "single quotes keep spaces",
			line: `PUT k 'hello world'`,
			want: []token{{"PUT", false}, {"k", false}, {"hello world", true}},
		},
		{
			name: "empty quoted value",
			line: `PUT k ""`,
			want: []token{{"PUT", false}, {"k", false}, {"", true}},
		},
		{
			name: "escaped double quote",
			line: `PUT k "say \"hi\""`,
			want: []token{{"PUT", false}, {"k", false}, {`say "hi"`, true}},
		},
		{
			name: "escaped backslash",
			line: `PUT k "a\\b"`,
			want: []token{{"PUT", false}, {"k", false}, {`a\b`, true}},
		},
		{
			name: "single quote inside double quotes needs no escape",
			line: `PUT k "it's"`,
			want: []token{{"PUT", false}, {"k", false}, {"it's", true}},
		},
		{
			name: "escaped single quote inside single quotes",
			line: `PUT k 'it\'s'`,
			want: []token{{"PUT", false}, {"k", false}, {"it's", true}},
		},
		{
			name: "reserved characters are allowed inside quotes",
			line: `PUT k "a;(b)"`,
			want: []token{{"PUT", false}, {"k", false}, {"a;(b)", true}},
		},
		{
			name: "non-ASCII characters",
			line: "PUT raktas ąčę",
			want: []token{{"PUT", false}, {"raktas", false}, {"ąčę", false}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := lex(tt.line)
			if err != nil {
				t.Fatalf("lex(%q) error: %v", tt.line, err)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("lex(%q) = %v, want %v", tt.line, got, tt.want)
			}
		})
	}
}

func TestLexErrors(t *testing.T) {
	tests := []struct {
		name       string
		line       string
		wantColumn int
	}{
		{name: "unterminated double quote", line: `PUT k "abc`, wantColumn: 7},
		{name: "unterminated single quote", line: `PUT k 'abc`, wantColumn: 7},
		{name: "backslash at the end of a quote", line: `PUT k "abc\`, wantColumn: 7},
		{name: "unknown escape in double quotes", line: `PUT k "a\qb"`, wantColumn: 7},
		{name: "unknown escape in single quotes", line: `PUT k 'a\nb'`, wantColumn: 9},
		{name: "quote inside a word", line: `PUT ab"c`, wantColumn: 7},
		{name: "no space after closing quote", line: `PUT "a"b`, wantColumn: 8},
		{name: "reserved semicolon", line: "GET a;", wantColumn: 6},
		{name: "reserved parenthesis", line: "(GET a", wantColumn: 1},
		{name: "column counts characters, not bytes", line: "PUT ą ;", wantColumn: 7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := lex(tt.line)
			if !errors.Is(err, ErrSyntax) {
				t.Fatalf("lex(%q) error = %v, want ErrSyntax", tt.line, err)
			}
			wantText := fmt.Sprintf("at column %d", tt.wantColumn)
			if !strings.Contains(err.Error(), wantText) {
				t.Fatalf("lex(%q) error = %q, want it to contain %q", tt.line, err, wantText)
			}
		})
	}
}
