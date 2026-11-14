package query

import (
	"fmt"
	"strings"
)

type parsedLine struct {
	name string
	args []string
}

// parse turns a line into a command name + arguments.
// A blank line gives an empty name and no error.
func parse(line string) (parsedLine, error) {
	tokens, err := lex(line)
	if err != nil {
		return parsedLine{}, err
	}
	if len(tokens) == 0 {
		return parsedLine{}, nil
	}
	if tokens[0].hasQuotes {
		return parsedLine{}, fmt.Errorf("%w: command name must not be quoted", ErrSyntax)
	}

	args := []string{}
	for _, t := range tokens[1:] {
		args = append(args, t.value)
	}

	return parsedLine{
		name: strings.ToUpper(tokens[0].value),
		args: args,
	}, nil
}
