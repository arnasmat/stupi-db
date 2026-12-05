package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// todo - maybe it'd be cleaner to move most of the logic to some config helper file or smt? idk
// todo: config file locationa cj turetu managint db, ne jis pats save? kzn
const configFileName = "stupi.conf"

type (
	setHandler func(value string) error
	getHandler func() (string, error)
)

type Stage uint8

const (
	StageBeforeCreate Stage = iota + 1
	StageOnOpen
	StageWhileRunning
)

type Setting struct {
	name          string
	defaultValue  string
	documentation string
	Stage         Stage
	Get           getHandler
	set           setHandler
}

func (s Setting) Set(value string) error {
	if s.Stage != StageWhileRunning {
		return fmt.Errorf("%s can only be configured %s", s.name, s.Stage)
	}
	if s.set == nil {
		return fmt.Errorf("%s cannot be configured", s.name)
	}
	return s.set(value)
}

func (stage Stage) String() string {
	switch stage {
	case StageBeforeCreate:
		return "before database creation"
	case StageOnOpen:
		return "when the database opens"
	case StageWhileRunning:
		return "while the database is running"
	default:
		return "idk bruh we forgot to add a stage for htis lmao"
	}
}

func Settings() map[string]Setting {
	all := []Setting{
		pageSizeSetting(),
	}

	registry := make(map[string]Setting)
	for _, c := range all {
		registry[c.name] = c
	}
	return registry
}

// todo: CIA PVZ, PAGESIZE NEREIKTU KEIST KOL DB RUNNINA NES TAI BREAKINS THINGS, SITO PVZ NENAUDOT GERIAU.
// ARBA REIK DUOMABZE KURIANT SITA SETTINGA NUSTATYT? SOMETHING IDK
const pageSize = "PAGESIZE"

func pageSizeSetting() Setting {
	return Setting{name: pageSize, defaultValue: "8192", documentation: "PAGESIZE=X, where X is natural int and X==2^n for any natural int n, min value 2048", Stage: StageBeforeCreate, Get: getPageSize, set: setPageSize}
}

func getPageSize() (string, error) {
	return pageSizeSetting().getSettingOrDefault()
}

func PageSize() (uint32, error) {
	value, err := getPageSize()
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", pageSize, err)
	}
	return parsePageSize(value)
}

func setPageSize(value string) error {
	if _, err := parsePageSize(value); err != nil {
		return err
	}
	return setSetting(pageSize, value)
}

func parsePageSize(value string) (uint32, error) {
	parsed, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", pageSize, err)
	}
	if parsed < 2048 {
		return 0, fmt.Errorf("%s must be at least 2048", pageSize)
	}
	if parsed&(parsed-1) != 0 {
		return 0, fmt.Errorf("%s must be a power of 2", pageSize)
	}
	return uint32(parsed), nil
}

var ErrSettingNotFound = errors.New("not found in file")

func (s Setting) getSettingOrDefault() (string, error) {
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
		return "", err
	}

	_, value, found := strings.Cut(line, "=")
	if !found {
		return "", fmt.Errorf("invalid %s entry", name)
	}
	return strings.TrimSpace(value), nil
}

func setSetting(name string, value string) error {
	line, err := findSettingInConfFile(name)
	if errors.Is(err, ErrSettingNotFound) {
		return addNewSetting(name, value)
	}
	if err != nil {
		return err
	}

	newContent := fmt.Sprintf("%s=%s", name, value)
	return changeLine(line, newContent)
}

func findSettingInConfFile(name string) (string, error) {
	f, err := os.OpenFile(configFileName, os.O_RDONLY|os.O_CREATE, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()

	// todo - cia cj galima ne su openfile ir scanner o su readfile

	scanner := bufio.NewScanner(f)

	for scanner.Scan() {
		line := scanner.Text()
		key, _, hasValue := strings.Cut(line, "=")
		if hasValue && strings.TrimSpace(key) == name {
			return line, nil
		}
	}

	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", ErrSettingNotFound
}

func addNewSetting(name string, value string) error {
	// todo: idk ar siti perms right
	f, err := os.OpenFile(configFileName, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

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

	updated := bytes.ReplaceAll(data, []byte(oldValue), []byte(newValue))

	info, err := os.Stat(configFileName)
	if err != nil {
		return err
	}
	return os.WriteFile(configFileName, updated, info.Mode().Perm())
}
