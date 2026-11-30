package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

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
	cluster, err := openCluster(directory, clusterSize, false)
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
		cluster, err = openCluster(directory, clusterSize, true)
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
