package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	address := flag.String("connect", "localhost:5001", "address of any node of the cluster")
	flag.Parse()

	if err := runCLI(os.Stdin, os.Stdout, *address); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCLI(in io.Reader, out io.Writer, address string) (err error) {
	client, err := connect(address)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, client.Close())
	}()

	return runREPL(in, out, client)
}
