package config

import (
	"slices"
	"strings"
)

type Manager struct {
	stage         Stage
	initialValues map[string]string
}

func NewManager(stage Stage) Manager {
	return Manager{stage: stage}
}

func (manager Manager) WithInitialValues(values map[string]string) Manager {
	manager.initialValues = make(map[string]string, len(values))
	for name, value := range values {
		manager.initialValues[strings.ToUpper(name)] = value
	}
	return manager
}

func (manager Manager) Settings() []Setting {
	var matching []Setting
	for _, setting := range Settings() {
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
	setting, exists := Settings()[strings.ToUpper(name)]
	return setting, exists && setting.Stage == manager.stage
}

func (manager Manager) Get(name string) (string, bool, error) {
	setting, exists := manager.setting(name)
	if !exists {
		return "", false, nil
	}
	if value, exists := manager.initialValues[setting.Name]; exists {
		return value, true, nil
	}
	value, err := setting.Get()
	return value, true, err
}

func (manager Manager) Set(name string, value string) (bool, error) {
	setting, exists := manager.setting(name)
	if !exists {
		return false, nil
	}
	if err := setting.Set(value); err != nil {
		return true, err
	}
	delete(manager.initialValues, setting.Name)
	return true, nil
}
