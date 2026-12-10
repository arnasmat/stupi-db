// VIBECODED TESTS BY AI

package query

import (
	"errors"
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name     string
		tokens   []token
		wantName string
		wantArgs []string
	}{
		{name: "no tokens", tokens: nil, wantName: "", wantArgs: nil},
		{
			name:     "command without arguments",
			tokens:   []token{{value: "GET"}},
			wantName: "GET",
			wantArgs: []string{},
		},
		{
			name:     "command name is uppercased, arguments are not",
			tokens:   []token{{value: "get"}, {value: "MyKey"}},
			wantName: "GET",
			wantArgs: []string{"MyKey"},
		},
		{
			name:     "quoted arguments are kept as they are",
			tokens:   []token{{value: "PUT"}, {value: "k"}, {value: "hello world", hasQuotes: true}},
			wantName: "PUT",
			wantArgs: []string{"k", "hello world"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parse(tt.tokens)
			if err != nil {
				t.Fatalf("parse error: %v", err)
			}
			if got.name != tt.wantName {
				t.Errorf("name = %q, want %q", got.name, tt.wantName)
			}
			if !slices.Equal(got.args, tt.wantArgs) {
				t.Errorf("args = %q, want %q", got.args, tt.wantArgs)
			}
		})
	}
}

func TestParseRejectsQuotedCommandName(t *testing.T) {
	_, err := parse([]token{{value: "GET", hasQuotes: true}, {value: "k"}})
	if !errors.Is(err, ErrSyntax) {
		t.Fatalf("err = %v, want ErrSyntax", err)
	}
}

func TestParseRejectsAliasAsCommandName(t *testing.T) {
	_, err := parse([]token{{value: "get", isAlias: true}, {value: "k"}})
	if !errors.Is(err, ErrSyntax) {
		t.Fatalf("err = %v, want ErrSyntax", err)
	}
}
