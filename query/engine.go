package query

import (
	"errors"
	"fmt"
)

var ErrUnknownCommand = errors.New("unknown command")

var ErrWrongArgsCount = errors.New("wrong number of arguments")

type Engine struct {
	storage  Storage
	commands map[string]command
}

func NewEngine(storage Storage) *Engine {
	return &Engine{
		storage:  storage,
		commands: commandsRegistry(),
	}
}

func (engine *Engine) Execute(line string) (string, error) {
	input, err := parse(line)
	if err != nil {
		return "", err
	}
	if input.name == "" {
		return "", nil
	}

	command, ok := engine.commands[input.name]
	if !ok {
		return "", fmt.Errorf("%w '%s'", ErrUnknownCommand, input.name)
	}
	if len(input.args) != command.argsCount {
		return "", fmt.Errorf("%w for %s (usage: %s)", ErrWrongArgsCount, command.name, command.documentation)
	}
	return command.query(engine.storage, input.args)
}
