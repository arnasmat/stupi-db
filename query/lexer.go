package query

import "strings"

func lex(line string) []string {
	return strings.Fields(line)
}
