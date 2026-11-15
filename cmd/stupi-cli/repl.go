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
			if _, err := fmt.Fprint(out, prompt); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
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
			if _, writeErr := fmt.Fprintln(out, "error:", err); writeErr != nil {
				return fmt.Errorf("write output: %w", writeErr)
			}
			continue
		}
		if output != "" {
			if _, err := fmt.Fprintln(out, output); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	return nil
}
