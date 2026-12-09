package config

import (
	"errors"
	"os"
	"testing"
)

func TestManagerInitialValuesYieldToSuccessfulEdits(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(configFileName, []byte("PAGESIZE=16384\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	initial := map[string]string{"pagesize": "4096"}
	manager := NewManager(StageBeforeCreate).WithInitialValues(initial)
	initial["pagesize"] = "2048"
	if value, found, err := manager.Get("PaGeSiZe"); err != nil || !found || value != "4096" {
		t.Fatalf("initial value = (%q, %t, %v), want 4096", value, found, err)
	}
	if size, err := PageSize(); err != nil || size != 16384 {
		t.Fatalf("initial value changed configuration file: (%d, %v)", size, err)
	}
	if found, err := manager.Set("PAGESIZE", "3000"); !found || err == nil {
		t.Fatalf("invalid edit = (%t, %v)", found, err)
	}
	if value, _, err := manager.Get("PAGESIZE"); err != nil || value != "4096" {
		t.Fatalf("invalid edit discarded initial value: (%q, %v)", value, err)
	}
	if found, err := manager.Set("pagesize", "8192"); !found || err != nil {
		t.Fatalf("valid edit = (%t, %v)", found, err)
	}
	if value, _, err := manager.Get("PAGESIZE"); err != nil || value != "8192" {
		t.Fatalf("edited value = (%q, %v), want 8192", value, err)
	}
	if size, err := PageSize(); err != nil || size != 8192 {
		t.Fatalf("persisted edit = (%d, %v), want 8192", size, err)
	}
}

func TestManagerInitialValuesRespectStageAndDoNotCreateFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, stage := range []Stage{StageBeforeCreate, StageWhileRunning} {
		manager := NewManager(stage).WithInitialValues(map[string]string{
			PageSizeName: "4096",
			"UNKNOWN":    "value",
		})
		if _, found, err := manager.Get(PageSizeName); err != nil || found != (stage == StageBeforeCreate) {
			t.Fatalf("stage %s Get(PAGESIZE) = (_, %t, %v)", stage, found, err)
		}
		if _, found, err := manager.Get("UNKNOWN"); err != nil || found {
			t.Fatalf("Get(UNKNOWN) = (_, %t, %v)", found, err)
		}
	}
	if _, err := os.Stat(configFileName); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading initial values created a file: %v", err)
	}
}
