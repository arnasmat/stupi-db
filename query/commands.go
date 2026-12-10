package query

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/arnasmat/stupi-db/algorithms/bplustree"
	"github.com/arnasmat/stupi-db/config"
)

type handler func(storage Storage, args []string) (string, error)

type command struct {
	name          string
	argsCount     int
	documentation string
	query         handler
}

func commands(configuration config.Manager) map[string]command {
	all := []command{
		clearCommand(),
		getCommand(),
		putCommand(),
		deleteCommand(),
		getRangeCommand(),
		traverseCommand(),
		continueCommand(),
		leaderCommand(),
		addNodeCommand(),
		removeNodeCommand(),
		nodesCommand(),
		aliasCommand(),
		unaliasCommand(),
		aliasesCommand(),
	}

	registry := configurationCommands(configuration)
	for _, c := range all {
		registry[c.name] = c
	}
	return registry
}

func configurationCommands(configuration config.Manager) map[string]command {
	registry := make(map[string]command)
	for _, c := range []command{
		confSetCommand(configuration),
		confGetCommand(configuration),
		confListCommand(configuration),
	} {
		registry[c.name] = c
	}
	registry["HELP"] = helpCommand(registry)
	return registry
}

func helpCommand(registry map[string]command) command {
	return command{
		name: "HELP", argsCount: 0, documentation: "HELP",
		query: func(_ Storage, _ []string) (string, error) {
			var documentation []string
			for _, command := range registry {
				documentation = append(documentation, command.documentation)
			}
			slices.Sort(documentation)
			return strings.Join(documentation, "\n"), nil
		},
	}
}

func confGetCommand(configuration config.Manager) command {
	return command{
		name:          "CONFGET",
		argsCount:     1,
		documentation: "CONFGET <setting>",
		query: func(storage Storage, args []string) (string, error) {
			if storage != nil && strings.EqualFold(args[0], config.PageSizeName) {
				pageSize, err := storage.PageSize()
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
		query: func(_ Storage, args []string) (string, error) {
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
		query: func(_ Storage, _ []string) (string, error) {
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

func clearCommand() command {
	return command{
		name:          "CLEAR",
		argsCount:     0,
		documentation: "CLEAR",
		query: func(_ Storage, _ []string) (string, error) {
			return "\033[2J\033[H", nil
		},
	}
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
	prettyPrint, err := config.PrettyPrint()
	if err != nil {
		return "", fmt.Errorf("get pretty-print setting: %w", err)
	}
	return formatValue(value, prettyPrint), nil
}

func formatValue(value []byte, prettyPrint bool) string {
	if prettyPrint && utf8.Valid(value) {
		return string(value)
	}
	return strconv.Quote(string(value))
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

func getRangeCommand() command {
	return command{name: "GETRANGE", argsCount: 2, documentation: "GETRANGE <start> <end>", query: queryGetRange}
}

func queryGetRange(storage Storage, args []string) (string, error) {
	entries, err := storage.GetRange([]byte(args[0]), []byte(args[1]))
	if err != nil {
		return "", fmt.Errorf("getrange: %w", err)
	}
	prettyPrint, err := config.PrettyPrint()
	if err != nil {
		return "", fmt.Errorf("getrange pretty-print setting: %w", err)
	}
	return formatEntries(entries, prettyPrint), nil
}

func traverseCommand() command {
	return command{name: "TRAVERSE", argsCount: 2, documentation: "TRAVERSE <start> <page-size>", query: queryTraverse}
}

func queryTraverse(storage Storage, args []string) (string, error) {
	pageSize, err := strconv.Atoi(args[1])
	if err != nil || pageSize <= 0 {
		return "", bplustree.ErrInvalidPageSize
	}
	result, cursor, err := storage.Traverse([]byte(args[0]), pageSize)
	if err != nil {
		return "", fmt.Errorf("traverse: %w", err)
	}
	prettyPrint, err := config.PrettyPrint()
	if err != nil {
		return "", fmt.Errorf("traverse pretty-print setting: %w", err)
	}
	return formatTraversalResult(result, cursor, pageSize, prettyPrint), nil
}

func continueCommand() command {
	return command{name: "CONTINUE", argsCount: 1, documentation: "CONTINUE <cursor>", query: queryContinue}
}

func queryContinue(storage Storage, args []string) (string, error) {
	cursor, err := bplustree.Deserialize(args[0])
	if err != nil {
		return "", fmt.Errorf("continue: %w", err)
	}
	result, nextCursor, err := storage.Continue(cursor)
	if err != nil {
		return "", fmt.Errorf("continue: %w", err)
	}
	if len(result.Entries) == 0 {
		nextCursor = cursor
	}
	prettyPrint, err := config.PrettyPrint()
	if err != nil {
		return "", fmt.Errorf("continue pretty-print setting: %w", err)
	}
	return formatTraversalResult(result, nextCursor, cursor.PageSize, prettyPrint), nil
}

func leaderCommand() command {
	return command{name: "LEADER", argsCount: 1, documentation: "LEADER <node>", query: queryLeader}
}

func queryLeader(storage Storage, args []string) (string, error) {
	nodeID, err := strconv.Atoi(args[0])
	if err != nil {
		return "", fmt.Errorf("leader: node must be a number, got %q", args[0])
	}
	transferer, ok := storage.(leadershipTransferer)
	if !ok {
		return "", errors.New("leader: this storage has no leader to change")
	}
	if err := transferer.TransferLeadership(nodeID); err != nil {
		return "", fmt.Errorf("leader: %w", err)
	}
	return fmt.Sprintf("node %d is the leader", nodeID), nil
}

func addNodeCommand() command {
	return command{name: "ADDNODE", argsCount: 1, documentation: "ADDNODE <address>", query: queryAddNode}
}

func queryAddNode(storage Storage, args []string) (string, error) {
	manager, ok := storage.(clusterManager)
	if !ok {
		return "", errors.New("addnode: this storage is not a cluster")
	}
	nodeID, err := manager.AddNode(args[0])
	if err != nil {
		return "", fmt.Errorf("addnode: %w", err)
	}
	return fmt.Sprintf("node %d added as a learner, it gets a vote once it has caught up (see NODES)", nodeID), nil
}

func removeNodeCommand() command {
	return command{name: "REMOVENODE", argsCount: 1, documentation: "REMOVENODE <node>", query: queryRemoveNode}
}

func queryRemoveNode(storage Storage, args []string) (string, error) {
	nodeID, err := strconv.Atoi(args[0])
	if err != nil {
		return "", fmt.Errorf("removenode: node must be a number, got %q", args[0])
	}
	manager, ok := storage.(clusterManager)
	if !ok {
		return "", errors.New("removenode: this storage is not a cluster")
	}
	if err := manager.RemoveNode(nodeID); err != nil {
		return "", fmt.Errorf("removenode: %w", err)
	}
	return fmt.Sprintf("node %d removed", nodeID), nil
}

func nodesCommand() command {
	return command{name: "NODES", argsCount: 0, documentation: "NODES", query: queryNodes}
}

func queryNodes(storage Storage, _ []string) (string, error) {
	manager, ok := storage.(clusterManager)
	if !ok {
		return "", errors.New("nodes: this storage is not a cluster")
	}
	var output strings.Builder
	for _, node := range manager.Nodes() {
		role := "follower"
		switch {
		case node.IsLeader:
			role = "leader"
		case node.IsLearner:
			role = "learner"
		}
		fmt.Fprintf(&output, "%d %s %s", node.ID, node.Address, role)
		if node.IsSelf {
			output.WriteString(" (this node)")
		}
		output.WriteString("\n")
	}
	return strings.TrimSuffix(output.String(), "\n"), nil
}

func formatEntries(entries []bplustree.Entry, prettyPrint bool) string {
	var output strings.Builder
	for _, entry := range entries {
		fmt.Fprintf(&output, "%q = %s\n", entry.Key, formatValue(entry.Value, prettyPrint))
	}
	fmt.Fprintf(&output, "Count: %d", len(entries))
	return output.String()
}

func formatTraversalResult(result *bplustree.TraversalResult, cursor *bplustree.Cursor, pageSize int, prettyPrint bool) string {
	if cursor == nil && len(result.Entries) > 0 {
		cursor = &bplustree.Cursor{
			PageSize:        pageSize,
			LastReturnedKey: result.Entries[len(result.Entries)-1].Key,
		}
	}
	return fmt.Sprintf("%s\nHasMore: %t\nCursor: %q", formatEntries(result.Entries, prettyPrint), result.HasMore, cursor.Serialize())
}
