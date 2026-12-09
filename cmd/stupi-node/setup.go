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
	if _, err := fmt.Fprintln(out, "Configure new database: CONFGET, CONFSET, CONFLIST, CREATE, CANCEL"); err != nil {
		return false, err
	}
	if err := writeConfigSettings(out, configuration, cfg.PageSize); err != nil {
		return false, err
	}

	for {
		if _, err := fmt.Fprint(out, "create> "); err != nil {
			return false, err
		}
		line, readErr := input.ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return false, readErr
		}
		args := strings.Fields(line)
		if len(args) == 0 {
			if errors.Is(readErr, io.EOF) {
				return false, nil
			}
			continue
		}

		switch strings.ToUpper(args[0]) {
		case "CONF", "CONFLIST":
			if len(args) != 1 {
				if _, err := fmt.Fprintln(out, "usage: CONFLIST"); err != nil {
					return false, err
				}
				continue
			}
			if err := writeConfigSettings(out, configuration, cfg.PageSize); err != nil {
				return false, err
			}
		case "CONFGET":
			if len(args) != 2 {
				if _, err := fmt.Fprintln(out, "usage: CONFGET <setting>"); err != nil {
					return false, err
				}
				continue
			}
			value, found, err := creationSettingValue(configuration, cfg.PageSize, args[1])
			if err != nil {
				if _, writeErr := fmt.Fprintln(out, "error:", err); writeErr != nil {
					return false, writeErr
				}
			} else if !found {
				if _, err := fmt.Fprintln(out, "NOT FOUND"); err != nil {
					return false, err
				}
			} else if _, err := fmt.Fprintln(out, value); err != nil {
				return false, err
			}
		case "CONFSET":
			if len(args) != 3 {
				if _, err := fmt.Fprintln(out, "usage: CONFSET <setting> <value>"); err != nil {
					return false, err
				}
				continue
			}
			found, err := configuration.Set(args[1], args[2])
			if err != nil {
				if _, writeErr := fmt.Fprintln(out, "error:", err); writeErr != nil {
					return false, writeErr
				}
			} else if !found {
				if _, err := fmt.Fprintln(out, "NOT FOUND"); err != nil {
					return false, err
				}
			} else {
				if strings.EqualFold(args[1], config.PageSizeName) {
					// An explicit setup edit supersedes the initial flag value.
					cfg.PageSize = 0
				}
				if _, err := fmt.Fprintln(out, "OK"); err != nil {
					return false, err
				}
			}
		case "CREATE":
			if len(args) != 1 {
				if _, err := fmt.Fprintln(out, "usage: CREATE"); err != nil {
					return false, err
				}
				continue
			}
			if cfg.PageSize == 0 {
				pageSize, err := config.PageSize()
				if err != nil {
					if _, writeErr := fmt.Fprintln(out, "error:", err); writeErr != nil {
						return false, writeErr
					}
					continue
				}
				cfg.PageSize = pageSize
			}
			return true, nil
		case "CANCEL":
			return false, nil
		case "HELP":
			if _, err := fmt.Fprintln(out, "CONFGET <setting>\nCONFSET <setting> <value>\nCONFLIST\nCREATE\nCANCEL"); err != nil {
				return false, err
			}
		default:
			if _, err := fmt.Fprintf(out, "unknown creation command %q\n", args[0]); err != nil {
				return false, err
			}
		}
		if errors.Is(readErr, io.EOF) {
			return false, nil
		}
	}
}

func creationSettingValue(configuration config.Manager, pageSize uint32, name string) (string, bool, error) {
	if strings.EqualFold(name, config.PageSizeName) && pageSize != 0 {
		return strconv.FormatUint(uint64(pageSize), 10), true, nil
	}
	return configuration.Get(name)
}

func writeConfigSettings(out io.Writer, configuration config.Manager, pageSize uint32) error {
	for _, setting := range configuration.Settings() {
		value, found, err := creationSettingValue(configuration, pageSize, setting.Name)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if _, err := fmt.Fprintf(out, "%s=%s (%s)\n", setting.Name, value, setting.Documentation); err != nil {
			return err
		}
	}
	return nil
}
