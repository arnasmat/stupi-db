package query

import (
	"errors"
	"strings"
)

type token struct {
	value     string
	hasQuotes bool
}

func lex(line string) ([]token, error) {
	textSplitByQuotes := strings.Split(line, "\"")
	if len(textSplitByQuotes)%2 == 0 {
		return nil, errors.New("unterminated quote")
	}

	tokens := []token{}
	for i := 0; i < len(textSplitByQuotes); i++ {
		if i%2 == 1 {
			tokens = append(tokens, token{value: textSplitByQuotes[i], hasQuotes: true})
		} else {
			piecesOfText := strings.Fields(textSplitByQuotes[i])
			for _, pieceOfText := range piecesOfText {
				tokens = append(tokens, token{value: pieceOfText, hasQuotes: false})
			}
		}
	}
	return tokens, nil
}
