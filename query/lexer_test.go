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
			want: []token{{value: "PUT"}, {value: "key"}, {value: "value"}},
		},
		{
			name: "extra spaces and tabs between words",
			line: "  GET \t  key  ",
			want: []token{{value: "GET"}, {value: "key"}},
		},
		{
			name: "double quotes keep spaces",
			line: `PUT k "hello world"`,
			want: []token{{value: "PUT"}, {value: "k"}, {value: "hello world", hasQuotes: true}},
		},
		{
			name: "single quotes keep spaces",
			line: `PUT k 'hello world'`,
			want: []token{{value: "PUT"}, {value: "k"}, {value: "hello world", hasQuotes: true}},
		},
		{
			name: "empty quoted value",
			line: `PUT k ""`,
			want: []token{{value: "PUT"}, {value: "k"}, {value: "", hasQuotes: true}},
		},
		{
			name: "escaped double quote",
			line: `PUT k "say \"hi\""`,
			want: []token{{value: "PUT"}, {value: "k"}, {value: `say "hi"`, hasQuotes: true}},
		},
		{
			name: "escaped backslash",
			line: `PUT k "a\\b"`,
			want: []token{{value: "PUT"}, {value: "k"}, {value: `a\b`, hasQuotes: true}},
		},
		{
			name: "single quote inside double quotes needs no escape",
			line: `PUT k "it's"`,
			want: []token{{value: "PUT"}, {value: "k"}, {value: "it's", hasQuotes: true}},
		},
		{
			name: "escaped single quote inside single quotes",
			line: `PUT k 'it\'s'`,
			want: []token{{value: "PUT"}, {value: "k"}, {value: "it's", hasQuotes: true}},
		},
		{
			name: "reserved characters are allowed inside quotes",
			line: `PUT k "a;(b)"`,
			want: []token{{value: "PUT"}, {value: "k"}, {value: "a;(b)", hasQuotes: true}},
		},
		{
			name: "non-ASCII characters",
			line: "PUT raktas ąčę",
			want: []token{{value: "PUT"}, {value: "raktas"}, {value: "ąčę"}},
		},
		{
			name: "alias, and the word after it is not an alias",
			line: "PUT $me value",
			want: []token{{value: "PUT"}, {value: "me", isAlias: true}, {value: "value"}},
		},
		{
			name: "alias at the end of the line",
			line: "GET $me",
			want: []token{{value: "GET"}, {value: "me", isAlias: true}},
		},
		{
			name: "double quoted alias name, and the word after it is not an alias",
			line: `PUT $"x y z" value`,
			want: []token{{value: "PUT"}, {value: "x y z", hasQuotes: true, isAlias: true}, {value: "value"}},
		},
		{
			name: "single quoted alias name",
			line: `GET $'x y z'`,
			want: []token{{value: "GET"}, {value: "x y z", hasQuotes: true, isAlias: true}},
		},
		{
			name: "dollar inside quotes is plain text",
			line: `PUT "$me" '$5'`,
			want: []token{{value: "PUT"}, {value: "$me", hasQuotes: true}, {value: "$5", hasQuotes: true}},
		},
		{
			name: "dollar alone or inside a word is plain text",
			line: "PUT $ a$b",
			want: []token{{value: "PUT"}, {value: "$"}, {value: "a$b"}},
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
		{name: "quote inside an alias name", line: `GET $a"b"`, wantColumn: 7},
		{name: "unterminated quoted alias name", line: `GET $"abc`, wantColumn: 6},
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
