package query

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

var ErrSyntax = errors.New("syntax error")

type token struct {
	value     string
	hasQuotes bool
	isAlias   bool
}

func lex(line string) ([]token, error) {
	var tokens []token
	var current strings.Builder
	inWord := false
	inQuotes := false
	isAlias := false
	quoteChar := byte('"') // which quote opened the current word: " or '
	quoteStart := 0

	finishWord := func(quoted bool) {
		value := current.String()
		if !quoted && len(value) > 1 && value[0] == '$' {
			value = value[1:]
			isAlias = true
		}
		tokens = append(tokens, token{value: value, hasQuotes: quoted, isAlias: isAlias})
		current.Reset()
		inWord = false
		isAlias = false
	}

	for i := 0; i < len(line); i++ {
		c := line[i]

		if inQuotes {
			switch c {
			case '\\':
				if i+1 >= len(line) {
					return nil, syntaxErrorMessage(line, quoteStart, "unterminated quote")
				}
				if quoteChar == '"' {
					i++
					continue
				}
				next := line[i+1]
				if next != quoteChar && next != '\\' {
					return nil, syntaxErrorMessage(line, i, fmt.Sprintf(`unknown escape (only \%c and \\ are allowed)`, quoteChar))
				}
				current.WriteByte(next)
				i++
			case quoteChar:
				if quoteChar == '"' {
					value, err := strconv.Unquote(line[quoteStart : i+1])
					if err != nil {
						return nil, syntaxErrorMessage(line, quoteStart, err.Error())
					}
					current.WriteString(value)
				}
				inQuotes = false
				finishWord(true)
				if i+1 < len(line) && !isSpace(line[i+1]) {
					return nil, syntaxErrorMessage(line, i+1, "expected space after closing quote")
				}
			default:
				if quoteChar == '\'' {
					current.WriteByte(c)
				}
			}
			continue
		}

		switch {
		case isSpace(c):
			if inWord {
				finishWord(false)
			}
		case isQuote(c):
			if inWord {
				if current.String() != "$" {
					return nil, syntaxErrorMessage(line, i, "unexpected quote")
				}
				current.Reset()
				inWord = false
				isAlias = true
			}
			inQuotes = true
			quoteChar = c
			quoteStart = i
		case isReserved(c):
			return nil, syntaxErrorMessage(line, i, fmt.Sprintf("reserved character '%c' (put it in quotes to use it in a key or value)", c))
		default:
			current.WriteByte(c)
			inWord = true
		}
	}

	if inQuotes {
		return nil, syntaxErrorMessage(line, quoteStart, "unterminated quote")
	}
	if inWord {
		finishWord(false)
	}
	return tokens, nil
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t'
}

func isQuote(c byte) bool {
	return c == '"' || c == '\''
}

func isReserved(c byte) bool {
	return c == ';' || c == '(' || c == ')'
}

func syntaxErrorMessage(line string, pos int, message string) error {
	column := utf8.RuneCountInString(line[:pos]) + 1
	return fmt.Errorf("%w: %s at column %d", ErrSyntax, message, column)
}
