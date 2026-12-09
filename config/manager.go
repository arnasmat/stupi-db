package config

import (
	"slices"
	"strings"
)

type Manager struct {
	stage    Stage
	settings map[string]Setting
}

func NewManager(stage Stage) Manager {
	return Manager{stage: stage, settings: Settings()}
}

func (manager Manager) Settings() []Setting {
	var matching []Setting
	for _, setting := range manager.settings {
		if setting.Stage == manager.stage {
			matching = append(matching, setting)
		}
	}
	slices.SortFunc(matching, func(left, right Setting) int {
		return strings.Compare(left.Name, right.Name)
	})
	return matching
}

func (manager Manager) setting(name string) (Setting, bool) {
	setting, exists := manager.settings[strings.ToUpper(name)]
	return setting, exists && setting.Stage == manager.stage
}

func (manager Manager) Has(name string) bool {
	_, exists := manager.setting(name)
	return exists
}

func (manager Manager) Get(name string) (string, bool, error) {
	setting, exists := manager.setting(name)
	if !exists {
		return "", false, nil
	}
	value, err := setting.Get()
	return value, true, err
}

func (manager Manager) Set(name string, value string) (bool, error) {
	setting, exists := manager.setting(name)
	if !exists {
		return false, nil
	}
	return true, setting.Set(value)
}
