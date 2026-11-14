package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/arnasmat/stupi-db/query"
)

func runREPL(in io.Reader, out io.Writer, engine *query.Engine, prompt string) error {
	scanner := bufio.NewScanner(in)
	for {
		if prompt != "" {
			fmt.Fprint(out, prompt)
		}
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "exit" || line == "quit" {
			break
		}

		output, err := engine.Execute(line)
		if err != nil {
			fmt.Fprintln(out, "(error)", err)
			continue
		}
		if output != "" {
			fmt.Fprintln(out, output)
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	return nil
}
