package query

import (
	"fmt"
	"strconv"
)

type handler func(storage Storage, args []string) (string, error)

type command struct {
	name          string
	argsCount     int
	documentation string
	query         handler
}

func commandsRegistry() map[string]command {
	all := []command{
		getCommand(),
		putCommand(),
		deleteCommand(),
	}

	registry := make(map[string]command)
	for _, c := range all {
		if _, alreadyExists := registry[c.name]; alreadyExists {
			panic("duplicate command: " + c.name)
		}
		registry[c.name] = c
	}
	return registry
}

func getCommand() command {
	return command{name: "GET", argsCount: 1, documentation: "GET <key>", query: queryGet}
}

func queryGet(storage Storage, args []string) (string, error) {
	key := args[0]

	value, isFound, err := storage.Get([]byte(key))
	if err != nil {
		return "", fmt.Errorf("get: %w", err)
	}
	if !isFound {
		return "NOT FOUND", nil
	}
	return strconv.Quote(string(value)), nil
}

func putCommand() command {
	return command{name: "PUT", argsCount: 2, documentation: "PUT <key> <value>", query: queryPut}
}

func queryPut(storage Storage, args []string) (string, error) {
	key := args[0]
	value := args[1]

	err := storage.Put([]byte(key), []byte(value))
	if err != nil {
		return "", fmt.Errorf("put: %w", err)
	}
	return "OK", nil
}

func deleteCommand() command {
	return command{name: "DEL", argsCount: 1, documentation: "DEL <key>", query: queryDelete}
}

func queryDelete(storage Storage, args []string) (string, error) {
	key := args[0]

	existed, err := storage.Delete([]byte(key))
	if err != nil {
		return "", fmt.Errorf("del: %w", err)
	}
	if !existed {
		return "NOT FOUND", nil
	}
	return "DELETED", nil
}
