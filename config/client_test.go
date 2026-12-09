package config

import (
	"errors"
	"os"
	"testing"
)

func TestNoWriteResponseIsSessionLocal(t *testing.T) {
	t.Chdir(t.TempDir())
	var enabled, otherEnabled bool
	manager := NewClientManager(&enabled)
	other := NewClientManager(&otherEnabled)
	if value, found, err := manager.Get("no_write_response"); err != nil || !found || value != "false" {
		t.Fatalf("default = (%q, %t, %v)", value, found, err)
	}
	if found, err := manager.Set(NoWriteResponseName, "true"); err != nil || !found || !enabled {
		t.Fatalf("enable = (%t, %v), enabled=%t", found, err, enabled)
	}
	if found, err := manager.Set(NoWriteResponseName, "invalid"); err == nil || !found || !enabled {
		t.Fatalf("invalid value = (%t, %v), enabled=%t", found, err, enabled)
	}
	if value, _, err := other.Get(NoWriteResponseName); err != nil || value != "false" {
		t.Fatalf("other session = (%q, %v)", value, err)
	}
	if NewManager(StageWhileRunning).Has(NoWriteResponseName) {
		t.Fatal("CLI setting leaked into node configuration")
	}
	if found, err := manager.Set(NoWriteResponseName, "false"); err != nil || !found || enabled {
		t.Fatalf("disable = (%t, %v), enabled=%t", found, err, enabled)
	}
	if _, err := os.Stat(configFileName); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session setting created a config file: %v", err)
	}
}
