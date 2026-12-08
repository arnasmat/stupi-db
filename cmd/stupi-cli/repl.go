package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

type session interface {
	Execute(line string) (string, error)
	Prompt() string
}

func runREPL(in io.Reader, out io.Writer, session session) error {
	scanner := bufio.NewScanner(in)
	for {
		if _, err := fmt.Fprint(out, session.Prompt()); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "exit" || line == "quit" {
			break
		}

		output, err := session.Execute(line)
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
