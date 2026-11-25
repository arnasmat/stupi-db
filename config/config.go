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
// todo: config file locationa cj turetu managint db, ne jis pats save? kzn
const configFileName = "stupi.conf"

type setHandler func(value string) error
type getHandler func() (string, error)

type Setting struct {
	name          string
	defaultValue  string
	documentation string
	Get           getHandler
	Set           setHandler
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
	return Setting{name: pageSize, defaultValue: "4096", documentation: "PAGESIZE=X, where X is natural int and X==2^n for any natural int n, min value 2048", Get: getPageSize, Set: setPageSize}
}

func getPageSize() (string, error) {
	return pageSizeSetting().getSettingOrDefault()
}

func setPageSize(value string) error {
	valNum, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return err
	}

	if valNum < 2048 {
		return fmt.Errorf("value less than minimum 2048")
	}

	logValue := math.Log2(valNum)
	if math.Pow(2, logValue) != valNum {
		// todo: cia gal ne nil err o custom errora padaryt? kzn apgalvot
		return fmt.Errorf("not power of 2")
	}

	return setSetting(pageSize, value)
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

	value := strings.Split(line, "=")[1]
	return value, nil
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
	defer f.Close()

	if err != nil {
		return "", err
	}

	// todo - cia cj galima ne su openfile ir scanner o su readfile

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
	f, err := os.OpenFile(configFileName, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o644)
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

	updated := bytes.ReplaceAll(data, []byte(oldValue), []byte(newValue))

	info, err := os.Stat(configFileName)
	if err != nil {
		return err
	}
	return os.WriteFile(configFileName, updated, info.Mode().Perm())
}
