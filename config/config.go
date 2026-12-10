package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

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
	Name          string
	defaultValue  string
	Documentation string
	Stage         Stage
	Get           getHandler
	set           setHandler
}

func (s Setting) Set(value string) error {
	if s.set == nil {
		return fmt.Errorf("%s cannot be configured", s.Name)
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
		return fmt.Sprintf("Stage(%d)", stage)
	}
}

func Settings() map[string]Setting {
	all := []Setting{
		pageSizeSetting(),
		prettyPrintSetting(),
	}

	registry := make(map[string]Setting)
	for _, c := range all {
		registry[c.Name] = c
	}
	return registry
}

const (
	PageSizeName    = "PAGESIZE"
	PrettyPrintName = "PRETTYPRINT"
)

func pageSizeSetting() Setting {
	return Setting{
		Name:          PageSizeName,
		defaultValue:  "8192",
		Documentation: "Page size in bytes; a power of 2, at least 2048",
		Stage:         StageBeforeCreate,
		Get:           getPageSize,
		set:           setPageSize,
	}
}

func prettyPrintSetting() Setting {
	return Setting{
		Name:          PrettyPrintName,
		defaultValue:  "false",
		Documentation: "Print valid UTF-8 query values as literal terminal text instead of quoted strings",
		Stage:         StageWhileRunning,
		Get:           getPrettyPrint,
		set:           setPrettyPrint,
	}
}

func getPageSize() (string, error) {
	return pageSizeSetting().getSettingOrDefault()
}

func getPrettyPrint() (string, error) {
	return prettyPrintSetting().getSettingOrDefault()
}

func setPrettyPrint(value string) error {
	prettyPrint, err := strconv.ParseBool(value)
	if err != nil {
		return fmt.Errorf("%s must be a boolean: %w", PrettyPrintName, err)
	}
	return setSetting(PrettyPrintName, strconv.FormatBool(prettyPrint))
}

func PageSize() (uint32, error) {
	value, err := getPageSize()
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", PageSizeName, err)
	}
	return ParsePageSize(value)
}

func setPageSize(value string) error {
	if _, err := ParsePageSize(value); err != nil {
		return err
	}
	return setSetting(PageSizeName, value)
}

func PrettyPrint() (bool, error) {
	value, err := getPrettyPrint()
	if err != nil {
		return false, fmt.Errorf("read %s: %w", PrettyPrintName, err)
	}
	prettyPrint, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean: %w", PrettyPrintName, err)
	}
	return prettyPrint, nil
}

func ParsePageSize(value string) (uint32, error) {
	parsed, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", PageSizeName, err)
	}
	if parsed < 2048 {
		return 0, fmt.Errorf("%s must be at least 2048", PageSizeName)
	}
	if parsed&(parsed-1) != 0 {
		return 0, fmt.Errorf("%s must be a power of 2", PageSizeName)
	}
	return uint32(parsed), nil
}

var ErrSettingNotFound = errors.New("not found in file")

func (s Setting) getSettingOrDefault() (string, error) {
	setting, err := getSetting(s.Name)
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
	data, err := os.ReadFile(configFileName)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	entry := fmt.Sprintf("%s=%s", name, value)
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		key, _, hasValue := strings.Cut(line, "=")
		if hasValue && strings.TrimSpace(key) == name {
			lines[i] = entry
			return os.WriteFile(configFileName, []byte(strings.Join(lines, "\n")), 0o644)
		}
	}

	content := string(data)
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return os.WriteFile(configFileName, []byte(content+entry+"\n"), 0o644)
}

func findSettingInConfFile(name string) (string, error) {
	f, err := os.Open(configFileName)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrSettingNotFound
	}
	if err != nil {
		return "", err
	}
	defer f.Close()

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
