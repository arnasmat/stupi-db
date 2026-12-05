package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/arnasmat/stupi-db/config"
	"github.com/arnasmat/stupi-db/query"
)

func main() {
	if err := runCLI(os.Stdin, os.Stdout, "stupi.db"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCLI(in io.Reader, out io.Writer, directory string) (err error) {
	input := bufio.NewReader(in)
	cluster, err := openCluster(directory, clusterSize, false, 0)
	if errors.Is(err, os.ErrNotExist) && !isFile(directory) {
		if _, err := fmt.Fprintf(out, "Database %q does not exist. Create it? [y/N] ", directory); err != nil {
			return err
		}
		answer, err := input.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer != "y" && answer != "yes" {
			return nil
		}
		shouldCreate, err := runCreateConfig(input, out)
		if err != nil {
			return err
		}
		if !shouldCreate {
			return nil
		}
		pageSize, err := config.PageSize()
		if err != nil {
			return fmt.Errorf("read config: %w", err)
		}
		cluster, err = openCluster(directory, clusterSize, true, pageSize)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, cluster.close())
	}()

	return runREPL(input, out, query.NewEngine(cluster.leader), "db> ")
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func runCreateConfig(input *bufio.Reader, out io.Writer) (bool, error) {
	configuration := config.NewManager(config.StageBeforeCreate)
	if _, err := fmt.Fprintln(out, "Configure new database: CONFGET, CONFSET, CONFLIST, CREATE, CANCEL"); err != nil {
		return false, err
	}
	if err := writeConfigSettings(out, configuration); err != nil {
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
		if len(line) == 0 && errors.Is(readErr, io.EOF) {
			return false, nil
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
			if err := writeConfigSettings(out, configuration); err != nil {
				return false, err
			}
		case "CONFGET":
			if len(args) != 2 {
				if _, err := fmt.Fprintln(out, "usage: CONFGET <setting>"); err != nil {
					return false, err
				}
				continue
			}
			value, found, err := configuration.Get(args[1])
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
			} else if _, err := fmt.Fprintln(out, "OK"); err != nil {
				return false, err
			}
		case "CREATE":
			if len(args) != 1 {
				if _, err := fmt.Fprintln(out, "usage: CREATE"); err != nil {
					return false, err
				}
				continue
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

func writeConfigSettings(out io.Writer, configuration config.Manager) error {
	settings := configuration.Settings()
	if len(settings) == 0 {
		_, err := fmt.Fprintln(out, "NO SETTINGS FOR THIS STAGE")
		return err
	}
	for _, setting := range settings {
		value, found, err := configuration.Get(setting.Name)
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
