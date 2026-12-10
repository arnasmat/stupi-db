package query

import (
	"fmt"
	"strings"
)

const (
	aliasPrefix    = "__alias:"
	aliasPrefixEnd = "__alias;"
)

func validateAliasName(name string) error {
	if name == "" {
		return fmt.Errorf("alias: name must not be empty")
	}
	return nil
}

func aliasKey(name string) []byte {
	return []byte(aliasPrefix + name)
}

func resolveAliases(storage Storage, tokens []token) error {
	for i := range tokens {
		if i == 0 || !tokens[i].isAlias {
			continue
		}
		if storage == nil {
			return fmt.Errorf("alias %q: aliases are not available before the database is created", tokens[i].value)
		}
		target, isFound, err := storage.Get(aliasKey(tokens[i].value))
		if err != nil {
			return fmt.Errorf("resolve alias: %w", err)
		}
		if !isFound {
			return fmt.Errorf("unknown alias %q", tokens[i].value)
		}
		tokens[i].value = string(target)
	}
	return nil
}

func queryAlias(storage Storage, args []string) (string, error) {
	name, target := args[0], args[1]
	if err := validateAliasName(name); err != nil {
		return "", err
	}
	if target == "" {
		return "", fmt.Errorf("alias: target must not be empty")
	}
	if err := storage.Put(aliasKey(name), []byte(target)); err != nil {
		return "", fmt.Errorf("alias: %w", err)
	}
	return "OK", nil
}

func aliasCommand() command {
	return command{name: "ALIAS", argsCount: 2, documentation: "ALIAS <name> <target>", query: queryAlias}
}

func queryUnalias(storage Storage, args []string) (string, error) {
	name := args[0]
	if err := validateAliasName(name); err != nil {
		return "", err
	}
	existed, err := storage.Delete(aliasKey(name))
	if err != nil {
		return "", fmt.Errorf("unalias: %w", err)
	}
	if !existed {
		return "NOT FOUND", nil
	}
	return "DELETED", nil
}

func unaliasCommand() command {
	return command{name: "UNALIAS", argsCount: 1, documentation: "UNALIAS <name>", query: queryUnalias}
}

func queryAliases(storage Storage, _ []string) (string, error) {
	entries, err := storage.GetRange([]byte(aliasPrefix), []byte(aliasPrefixEnd))
	if err != nil {
		return "", fmt.Errorf("aliases: %w", err)
	}
	if len(entries) == 0 {
		return "NO ALIASES", nil
	}
	var output strings.Builder
	for _, entry := range entries {
		name := strings.TrimPrefix(string(entry.Key), aliasPrefix)
		fmt.Fprintf(&output, "%q = %q\n", name, entry.Value)
	}
	return strings.TrimSuffix(output.String(), "\n"), nil
}

func aliasesCommand() command {
	return command{name: "ALIASES", argsCount: 0, documentation: "ALIASES", query: queryAliases}
}
