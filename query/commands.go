package query

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/config"
	"github.com/arnasmat/stupi-db/db"
)

type handler func(database *db.DB, args []string) (string, error)

type command struct {
	name          string
	argsCount     int
	documentation string
	query         handler
}

func commands(configuration config.Manager) map[string]command {
	all := []command{
		getCommand(),
		putCommand(),
		deleteCommand(),
		getRangeCommand(),
		traverseCommand(),
		continueCommand(),
		helpCommand(),
		confSetCommand(configuration),
		confGetCommand(configuration),
		confListCommand(configuration),
	}

	registry := make(map[string]command)
	for _, c := range all {
		registry[c.name] = c
	}
	return registry
}

func helpCommand() command {
	return command{name: "HELP", argsCount: 0, documentation: "HELP", query: queryHelp}
}

func queryHelp(_ *db.DB, _ []string) (string, error) {
	var documentation []string
	for _, command := range commands(config.NewManager(config.StageWhileRunning)) {
		documentation = append(documentation, command.documentation)
	}
	slices.Sort(documentation)
	return strings.Join(documentation, "\n"), nil
}

func confGetCommand(configuration config.Manager) command {
	return command{
		name:          "CONFGET",
		argsCount:     1,
		documentation: "CONFGET <setting>",
		query: func(database *db.DB, args []string) (string, error) {
			if strings.EqualFold(args[0], config.PageSizeName) {
				pageSize, err := database.PageSize()
				if err != nil {
					return "", err
				}
				return strconv.FormatUint(uint64(pageSize), 10), nil
			}
			value, found, err := configuration.Get(args[0])
			if err != nil {
				return "", err
			}
			if !found {
				return "NOT FOUND", nil
			}
			return value, nil
		},
	}
}

func confSetCommand(configuration config.Manager) command {
	return command{
		name:          "CONFSET",
		argsCount:     2,
		documentation: "CONFSET <setting> <value>",
		query: func(_ *db.DB, args []string) (string, error) {
			found, err := configuration.Set(args[0], args[1])
			if err != nil {
				return "", err
			}
			if !found {
				return "NOT FOUND", nil
			}
			return "", nil
		},
	}
}

func confListCommand(configuration config.Manager) command {
	return command{
		name:          "CONFLIST",
		argsCount:     0,
		documentation: "CONFLIST",
		query: func(_ *db.DB, _ []string) (string, error) {
			var output strings.Builder
			for _, setting := range configuration.Settings() {
				value, found, err := configuration.Get(setting.Name)
				if err != nil {
					return "", err
				}
				if !found {
					continue
				}
				fmt.Fprintf(&output, "%s=%s\t%s\n", setting.Name, value, setting.Documentation)
			}
			if output.Len() == 0 {
				return "NO SETTINGS FOR THIS STAGE", nil
			}
			return strings.TrimSuffix(output.String(), "\n"), nil
		},
	}
}

func getCommand() command {
	return command{name: "GET", argsCount: 1, documentation: "GET <key>", query: queryGet}
}

func queryGet(database *db.DB, args []string) (string, error) {
	key := args[0]

	value, isFound, err := database.Get([]byte(key))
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

func queryPut(database *db.DB, args []string) (string, error) {
	key := args[0]
	value := args[1]

	err := database.Put([]byte(key), []byte(value))
	if err != nil {
		return "", fmt.Errorf("put: %w", err)
	}
	return "OK", nil
}

func deleteCommand() command {
	return command{name: "DEL", argsCount: 1, documentation: "DEL <key>", query: queryDelete}
}

func queryDelete(database *db.DB, args []string) (string, error) {
	key := args[0]

	existed, err := database.Delete([]byte(key))
	if err != nil {
		return "", fmt.Errorf("del: %w", err)
	}
	if !existed {
		return "NOT FOUND", nil
	}
	return "DELETED", nil
}

func getRangeCommand() command {
	return command{name: "GETRANGE", argsCount: 2, documentation: "GETRANGE <start> <end>", query: queryGetRange}
}

func queryGetRange(database *db.DB, args []string) (string, error) {
	entries, err := database.GetRange([]byte(args[0]), []byte(args[1]))
	if err != nil {
		return "", fmt.Errorf("getrange: %w", err)
	}
	return formatEntries(entries), nil
}

func traverseCommand() command {
	return command{name: "TRAVERSE", argsCount: 2, documentation: "TRAVERSE <start> <page-size>", query: queryTraverse}
}

func queryTraverse(database *db.DB, args []string) (string, error) {
	pageSize, err := strconv.Atoi(args[1])
	if err != nil || pageSize <= 0 {
		return "", bplustree.ErrInvalidPageSize
	}
	result, cursor, err := database.Traverse([]byte(args[0]), pageSize)
	if err != nil {
		return "", fmt.Errorf("traverse: %w", err)
	}
	return formatTraversalResult(result, cursor, pageSize), nil
}

func continueCommand() command {
	return command{name: "CONTINUE", argsCount: 1, documentation: "CONTINUE <cursor>", query: queryContinue}
}

func queryContinue(database *db.DB, args []string) (string, error) {
	cursor, err := bplustree.Deserialize(args[0])
	if err != nil {
		return "", fmt.Errorf("continue: %w", err)
	}
	result, nextCursor, err := database.Continue(cursor)
	if err != nil {
		return "", fmt.Errorf("continue: %w", err)
	}
	if len(result.Entries) == 0 {
		nextCursor = cursor
	}
	return formatTraversalResult(result, nextCursor, cursor.PageSize), nil
}

func formatEntries(entries []bplustree.Entry) string {
	var output strings.Builder
	for _, entry := range entries {
		fmt.Fprintf(&output, "%q = %q\n", entry.Key, entry.Value)
	}
	fmt.Fprintf(&output, "Count: %d", len(entries))
	return output.String()
}

func formatTraversalResult(result *bplustree.TraversalResult, cursor *bplustree.Cursor, pageSize int) string {
	if cursor == nil && len(result.Entries) > 0 {
		cursor = &bplustree.Cursor{
			PageSize:        pageSize,
			LastReturnedKey: result.Entries[len(result.Entries)-1].Key,
		}
	}
	return fmt.Sprintf("%s\nHasMore: %t\nCursor: %q", formatEntries(result.Entries), result.HasMore, cursor.Serialize())
}
