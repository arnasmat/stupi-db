package server

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const idFileName = "node.id"

func loadOrCreateID(dir string) (int, error) {
	path := filepath.Join(dir, idFileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		id := 100000 + rand.IntN(900000)
		if err := saveID(path, id); err != nil {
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

func saveID(path string, id int) error {
	tempPath := path + ".tmp"
	file, err := os.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.WriteString(strconv.Itoa(id) + "\n"); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func syncDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
