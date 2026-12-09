package config

import (
	"errors"
	"os"
	"testing"
)

func TestManagerFiltersSettingsByStage(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, stage := range []Stage{StageBeforeCreate, StageOnOpen, StageWhileRunning} {
		t.Run(stage.String(), func(t *testing.T) {
			manager := NewManager(stage)
			available := stage == StageBeforeCreate
			settings := manager.Settings()
			if available {
				if len(settings) != 1 || settings[0].Name != PageSizeName {
					t.Fatalf("Settings() = %v, want PAGESIZE", settings)
				}
			} else if stage == StageWhileRunning {
				if len(settings) != 1 || settings[0].Name != NoWriteResponseName {
					t.Fatalf("Settings() = %v, want NO_WRITE_RESPONSE", settings)
				}
			} else if len(settings) != 0 {
				t.Fatalf("Settings() = %v, want no settings", settings)
			}
			if _, found, err := manager.Get("pagesize"); err != nil || found != available {
				t.Fatalf("Get(pagesize) = (_, %t, %v), want found=%t", found, err, available)
			}
			if found, err := manager.Set("pagesize", "8192"); err != nil || found != available {
				t.Fatalf("Set(pagesize) = (%t, %v), want found=%t", found, err, available)
			}
			if _, found, err := manager.Get("unknown"); err != nil || found {
				t.Fatalf("Get(unknown) = (_, %t, %v)", found, err)
			}
			if found, err := manager.Set("unknown", "value"); err != nil || found {
				t.Fatalf("Set(unknown) = (%t, %v)", found, err)
			}
		})
	}
}

func TestNoWriteResponseSetting(t *testing.T) {
	t.Chdir(t.TempDir())
	if enabled, err := NoWriteResponse(); err != nil || enabled {
		t.Fatalf("default = (%t, %v), want false", enabled, err)
	}
	if _, err := os.Stat(configFileName); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("default read created a config file: %v", err)
	}
	manager := NewManager(StageWhileRunning)
	if found, err := manager.Set(NoWriteResponseName, "true"); err != nil || !found {
		t.Fatalf("enable = (%t, %v)", found, err)
	}
	if value, found, err := NewManager(StageWhileRunning).Get(NoWriteResponseName); err != nil || !found || value != "true" {
		t.Fatalf("persisted value = (%q, %t, %v)", value, found, err)
	}
	if found, err := manager.Set(NoWriteResponseName, "invalid"); err == nil || !found {
		t.Fatalf("invalid value = (%t, %v)", found, err)
	}
	if enabled, err := NoWriteResponse(); err != nil || !enabled {
		t.Fatalf("enabled value = (%t, %v), want true", enabled, err)
	}
	if found, err := manager.Set(NoWriteResponseName, "false"); err != nil || !found {
		t.Fatalf("disable = (%t, %v)", found, err)
	}
	if enabled, err := NoWriteResponse(); err != nil || enabled {
		t.Fatalf("disabled value = (%t, %v), want false", enabled, err)
	}
}

func TestDefaultPageSizeDoesNotCreateConfigFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if got, err := PageSize(); err != nil || got != 8192 {
		t.Fatalf("PageSize() = (%d, %v), want 8192", got, err)
	}
	if _, err := os.Stat(configFileName); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("default read created config file: %v", err)
	}
}

func TestManagerValidatesPageSizeBeforeWriting(t *testing.T) {
	t.Chdir(t.TempDir())
	manager := NewManager(StageBeforeCreate)
	if found, err := manager.Set("pagesize", "16384"); err != nil || !found {
		t.Fatalf("Set(pagesize) = (%t, %v)", found, err)
	}
	for _, value := range []string{"", "abc", "-2048", "0", "1024", "3000", "4294967296"} {
		if found, err := manager.Set(PageSizeName, value); err == nil || !found {
			t.Errorf("Set(PAGESIZE, %q) = (%t, %v), want validation error", value, found, err)
		}
	}
	if got, found, err := manager.Get("PaGeSiZe"); err != nil || !found || got != "16384" {
		t.Fatalf("Get(PaGeSiZe) = (%q, %t, %v), want 16384", got, found, err)
	}
	if got, err := PageSize(); err != nil || got != 16384 {
		t.Fatalf("PageSize() = (%d, %v), want 16384", got, err)
	}
}

func TestPageSizeRejectsInvalidConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(configFileName, []byte("PAGESIZE=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PageSize(); err == nil {
		t.Fatal("PageSize accepted invalid configured size")
	}
}

func TestSetSettingPreservesOtherEntries(t *testing.T) {
	for _, test := range []struct {
		name, before, want string
	}{
		{"empty file", "", "PAGESIZE=16384\n"},
		{"append after newline", "OTHER=value\n", "OTHER=value\nPAGESIZE=16384\n"},
		{"append without newline", "OTHER=value", "OTHER=value\nPAGESIZE=16384\n"},
		{"exact key only", "OTHER=PAGESIZE=8192\nNOTPAGESIZE=8192\nPAGESIZE=8192\nTAIL=value\n", "OTHER=PAGESIZE=8192\nNOTPAGESIZE=8192\nPAGESIZE=16384\nTAIL=value\n"},
		{"whitespace", "  PAGESIZE = 8192 \nOTHER=value\n", "PAGESIZE=16384\nOTHER=value\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.WriteFile(configFileName, []byte(test.before), 0o600); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(configFileName)
			if err != nil {
				t.Fatal(err)
			}
			if err := setPageSize("16384"); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(configFileName)
			if err != nil || string(got) != test.want {
				t.Fatalf("config contents = (%q, %v), want %q", got, err, test.want)
			}
			if info, err := os.Stat(configFileName); err != nil || info.Mode().Perm() != before.Mode().Perm() {
				t.Fatalf("config file permissions changed: (%v, %v)", info, err)
			}
		})
	}
}

func TestManagerPropagatesConfigFileErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(configFileName, 0o700); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(StageBeforeCreate)
	if _, found, err := manager.Get(PageSizeName); err == nil || !found {
		t.Fatalf("Get(PAGESIZE) = (_, %t, %v), want file error", found, err)
	}
	if found, err := manager.Set(PageSizeName, "8192"); err == nil || !found {
		t.Fatalf("Set(PAGESIZE) = (%t, %v), want file error", found, err)
	}
}
