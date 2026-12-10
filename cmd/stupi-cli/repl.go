package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

type session interface {
	Execute(line string) (string, error)
	Prompt() string
}

func runREPL(in io.Reader, out io.Writer, session session) error {
	inputFile, inputIsFile := in.(*os.File)
	outputFile, outputIsFile := out.(*os.File)
	if inputIsFile && outputIsFile &&
		term.IsTerminal(int(inputFile.Fd())) && term.IsTerminal(int(outputFile.Fd())) {
		return runInteractiveREPL(inputFile, outputFile, session)
	}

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

		if err := executeREPLLine(line, out, session); err != nil {
			return err
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	return nil
}

func runInteractiveREPL(input *os.File, output *os.File, session session) (err error) {
	originalState, err := term.MakeRaw(int(input.Fd()))
	if err != nil {
		return fmt.Errorf("enable terminal input: %w", err)
	}
	defer func() {
		if restoreErr := term.Restore(int(input.Fd()), originalState); restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("restore terminal input: %w", restoreErr))
		}
	}()

	terminal := term.NewTerminal(terminalReadWriter{input: input, output: output}, "")
	if width, height, sizeErr := term.GetSize(int(input.Fd())); sizeErr == nil {
		_ = terminal.SetSize(width, height)
	}

	for {
		terminal.SetPrompt(session.Prompt())
		line, readErr := terminal.ReadLine()
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if errors.Is(readErr, term.ErrPasteIndicator) {
			readErr = nil
		}
		if readErr != nil {
			return fmt.Errorf("read input: %w", readErr)
		}

		line = strings.TrimSpace(line)
		if line == "exit" || line == "quit" {
			return nil
		}
		if err := executeREPLLine(line, terminal, session); err != nil {
			return err
		}
	}
}

func executeREPLLine(line string, out io.Writer, session session) error {
	output, err := session.Execute(line)
	if err != nil {
		if _, writeErr := fmt.Fprintln(out, "error:", err); writeErr != nil {
			return fmt.Errorf("write output: %w", writeErr)
		}
		return nil
	}
	if output != "" {
		if _, err := fmt.Fprintln(out, output); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
	}
	return nil
}

type terminalReadWriter struct {
	input  io.Reader
	output io.Writer
}

func (terminal terminalReadWriter) Read(buffer []byte) (int, error) {
	return terminal.input.Read(buffer)
}

func (terminal terminalReadWriter) Write(buffer []byte) (int, error) {
	return terminal.output.Write(buffer)
}
