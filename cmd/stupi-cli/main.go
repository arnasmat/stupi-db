package main

import (
	"fmt"
	"os"

	"github.com/arnasmat/stupi-db/internal/memstore"
	"github.com/arnasmat/stupi-db/query"
)

func main() {
	engine := query.NewEngine(memstore.New())

	if err := runREPL(os.Stdin, os.Stdout, engine, "db> "); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
