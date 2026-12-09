package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/arnasmat/stupi-db/config"
	"github.com/arnasmat/stupi-db/query"
	"github.com/arnasmat/stupi-db/server"
)

func prepareDatabaseCreation(in io.Reader, out io.Writer, cfg *server.Config, interactive bool) (bool, error) {
	if !interactive {
		return true, nil
	}
	// A mounted data directory can exist before its database does.
	if _, err := os.Stat(filepath.Join(cfg.Dir, "tree.db")); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}

	input := bufio.NewReader(in)
	if _, err := fmt.Fprintf(out, "Database %q does not exist. Create it? [y/N] ", cfg.Dir); err != nil {
		return false, err
	}
	answer, err := input.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "y" && answer != "yes" {
		return false, nil
	}
	return runCreateConfig(input, out, cfg)
}

func runCreateConfig(input *bufio.Reader, out io.Writer, cfg *server.Config) (bool, error) {
	configuration := config.NewManager(config.StageBeforeCreate)
	if cfg.PageSize != 0 {
		configuration = configuration.WithInitialValues(map[string]string{
			config.PageSizeName: strconv.FormatUint(uint64(cfg.PageSize), 10),
		})
	}
	engine := query.NewConfigurationEngine(configuration)
	if _, err := fmt.Fprintln(out, "Configure new database (CREATE to start, CANCEL to exit)."); err != nil {
		return false, err
	}
	for _, command := range []string{"HELP", "CONFLIST"} {
		output, err := engine.Execute(command)
		if err != nil {
			return false, err
		}
		if _, err := fmt.Fprintln(out, output); err != nil {
			return false, err
		}
	}

	for {
		if _, err := fmt.Fprint(out, "create> "); err != nil {
			return false, err
		}
		line, readErr := input.ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return false, readErr
		}
		line = strings.TrimSpace(line)
		args := strings.Fields(line)
		if len(args) == 0 {
			if errors.Is(readErr, io.EOF) {
				return false, nil
			}
			continue
		}

		var output string
		var err error
		switch strings.ToUpper(args[0]) {
		case "CREATE":
			if len(args) != 1 {
				err = fmt.Errorf("%w for CREATE (usage: CREATE)", query.ErrWrongArgsCount)
			} else {
				var value string
				value, _, err = configuration.Get(config.PageSizeName)
				if err == nil {
					cfg.PageSize, err = config.ParsePageSize(value)
				}
				if err == nil {
					return true, nil
				}
			}
		case "CANCEL":
			return false, nil
		default:
			output, err = engine.Execute(line)
		}
		if err != nil {
			if _, writeErr := fmt.Fprintln(out, "error:", err); writeErr != nil {
				return false, writeErr
			}
		} else if output != "" {
			if _, err := fmt.Fprintln(out, output); err != nil {
				return false, err
			}
		}
		if errors.Is(readErr, io.EOF) {
			return false, nil
		}
	}
}
