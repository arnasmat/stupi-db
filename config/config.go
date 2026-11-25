package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

// todo - maybe it'd be cleaner to move most of the logic to some config helper file or smt? idk
// Settings:
// pagesize
// upsert = bool
const configFileName = "stupi.conf"

type confFile os.File

type setHandler func(value string) error
type getHandler func() (string, error)

type setting struct {
	name          string
	defaultValue  string
	documentation string
	get           getHandler
	set           setHandler
}

func settings() map[string]setting {
	all := []setting{
		pageSizeSetting(),
	}

	registry := make(map[string]setting)
	for _, c := range all {
		registry[c.name] = c
	}
	return registry
}

const pageSize = "PAGESIZE"

func pageSizeSetting() setting {
	return setting{name: pageSize, defaultValue: "4096", documentation: "PAGESIZE=X, where X is natural int and X==2^n for any natural int n", get: getPageSize, set: setPageSize}
}

func getPageSize() (string, error) {
	return pageSizeSetting().getSettingOrDefault()
}

func setPageSize(value string) error {
	valNum, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return err
	}

	logValue := math.Log2(valNum)
	if math.Pow(2, valNum) != logValue {
		// todo: cia gal ne nil err o custom errora padaryt? kzn apgalvot
		return fmt.Errorf("not power of 2")
	}

	return setSetting(pageSize, value)
}

var ErrSettingNotFound = errors.New("not found in file")

func (s setting) getSettingOrDefault() (string, error) {
	setting, err := getSetting(s.name)
	if errors.Is(err, ErrSettingNotFound) {
		return s.defaultValue, nil
	}
	if err != nil {
		return "", err
	}
	return setting, nil
}

func getSetting(name string) (string, error) {
	line, err := findSettingInConfFile(name)
	if err != nil {
		return "", nil
	}

	value := strings.Split(line, "=")[1]
	return value, nil
}

func setSetting(name string, value string) error {
	line, err := findSettingInConfFile(name)
	if errors.Is(err, ErrSettingNotFound) {
		addNewSetting(name, value)
	}
	if err != nil {
		return err
	}

	newContent := fmt.Sprintf("%s=%s", name, value)
	return changeLine(line, newContent)
}

func findSettingInConfFile(name string) (string, error) {
	f, err := os.Open(configFileName)
	defer f.Close()

	if err != nil {
		return "", err
	}

	scanner := bufio.NewScanner(f)

	for scanner.Scan() {
		if strings.Contains(scanner.Text(), name) {
			return scanner.Text(), nil
		}
	}

	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", ErrSettingNotFound
}

func addNewSetting(name string, value string) error {
	// todo: idk ar siti perms right
	f, err := os.OpenFile(configFileName, os.O_APPEND|os.O_CREATE|os.O_EXCL, 0o644)
	defer f.Close()

	if err != nil {
		return err
	}

	text := fmt.Sprintf("%s=%s", name, value)
	_, err = f.WriteString(text)
	return err
}

func changeLine(oldValue string, newValue string) error {
	// i think sitas teoriskai bad jei failas massive bet aj idgaf, config failas nebus
	data, err := os.ReadFile(configFileName)
	if err != nil {
		return err
	}

	updated := bytes.ReplaceAll(data, []byte("old"), []byte("new"))

	info, err := os.Stat(configFileName)
	if err != nil {
		return err
	}
	return os.WriteFile(configFileName, updated, info.Mode().Perm())
}
