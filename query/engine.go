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
	storage       Storage
	commands      map[string]command
	configuration config.Manager
}

func NewEngine(storage Storage) *Engine {
	return &Engine{
		storage:  storage,
		commands: commands(config.NewManager(config.StageWhileRunning)),
	}
}

func NewClientEngine(noWriteResponse *bool) *Engine {
	configuration := config.NewClientManager(noWriteResponse)
	return &Engine{commands: commands(configuration), configuration: configuration}
}

func (engine *Engine) Execute(line string) (string, error) {
	parsed, err := parseLine(line)
	if err != nil {
		return "", err
	}
	return engine.execute(parsed)
}

func (engine *Engine) IsWrite(line string) bool {
	parsed, err := parseLine(line)
	return err == nil && engine.commands[parsed.name].write
}

func (engine *Engine) ExecuteConfiguration(line string) (string, bool, error) {
	parsed, err := parseLine(line)
	if err != nil {
		return "", true, err
	}
	command := engine.commands[parsed.name]
	if !command.configuration || (len(parsed.args) > 0 && !engine.configuration.Has(parsed.args[0])) {
		return "", false, nil
	}
	output, err := engine.execute(parsed)
	return output, true, err
}

func (engine *Engine) execute(parsedLine parsedLine) (string, error) {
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
