package server

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const idFileName = "node.id"

// loadOrCreateID returns the node id stored in dir, choosing a random one on first start.
// The id belongs to the data: moving the directory keeps it, a new directory is a new node.
func loadOrCreateID(dir string) (int, error) {
	path := filepath.Join(dir, idFileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		id := 100000 + rand.IntN(900000)
		if err := os.WriteFile(path, []byte(strconv.Itoa(id)+"\n"), 0o644); err != nil {
			return 0, fmt.Errorf("server: save node id: %w", err)
		}
		return id, nil
	}
	if err != nil {
		return 0, fmt.Errorf("server: read node id: %w", err)
	}
	id, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("server: %s does not contain a valid node id", path)
	}
	return id, nil
}
