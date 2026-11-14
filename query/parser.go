package query

import "strings"

type parsedLine struct {
	name string
	args []string
}

func parse(line string) parsedLine {
	tokens := lex(line)
	if len(tokens) == 0 {
		return parsedLine{}
	}
	return parsedLine{
		name: strings.ToUpper(tokens[0]),
		args: tokens[1:],
	}
}
