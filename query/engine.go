package query

import (
	"errors"
	"fmt"

	"github.com/arnasmat/stupi-db/config"
)

var (
	ErrUnknownCommand = errors.New("unknown command")
	ErrWrongArgsCount = errors.New("wrong number of arguments")
)

type Engine struct {
	storage  Storage
	commands map[string]command
}

func NewEngine(storage Storage) *Engine {
	return &Engine{
		storage:  storage,
		commands: commands(config.NewManager(config.StageWhileRunning)),
	}
}

func NewConfigurationEngine(configuration config.Manager) *Engine {
	return &Engine{commands: configurationCommands(configuration)}
}

func (engine *Engine) Execute(line string) (string, error) {
	tokens, err := lex(line)
	if err != nil {
		return "", err
	}
	if err := resolveAliases(engine.storage, tokens); err != nil {
		return "", err
	}
	parsedLine, err := parse(tokens)
	if err != nil {
		return "", err
	}
	if parsedLine.name == "" {
		return "", nil
	}

	command, ok := engine.commands[parsedLine.name]
	if !ok {
		return "", fmt.Errorf("%w '%s'", ErrUnknownCommand, parsedLine.name)
	}
	if len(parsedLine.args) != command.argsCount {
		return "", fmt.Errorf("%w for %s (usage: %s)", ErrWrongArgsCount, command.name, command.documentation)
	}
	return command.query(engine.storage, parsedLine.args)
}
