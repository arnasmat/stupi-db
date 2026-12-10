package query

import (
	"errors"
	"strings"
	"testing"

	"github.com/arnasmat/stupi-db/config"
)

func TestConfigurationEngineUsesSharedCommandHandlers(t *testing.T) {
	t.Chdir(t.TempDir())
	configuration := config.NewManager(config.StageBeforeCreate).WithInitialValues(map[string]string{
		config.PageSizeName: "4096",
	})
	engine := NewConfigurationEngine(configuration)
	for _, step := range []struct{ line, want string }{
		{"CONFGET pagesize", "4096"},
		{`confset "pagesize" "16384"`, ""},
		{`CONFGET "PAGESIZE"`, "16384"},
		{"CONFGET unknown", "NOT FOUND"},
		{"CONFSET unknown value", "NOT FOUND"},
		{"", ""},
	} {
		if got := executeCommand(t, engine, step.line); got != step.want {
			t.Fatalf("Execute(%q) = %q, want %q", step.line, got, step.want)
		}
	}
	if got := executeCommand(t, engine, "CONFLIST"); !strings.HasPrefix(got, "PAGESIZE=16384\t") {
		t.Fatalf("CONFLIST = %q", got)
	}
	if size, err := config.PageSize(); err != nil || size != 16384 {
		t.Fatalf("persisted configuration = (%d, %v), want 16384", size, err)
	}
}

func TestConfigurationEngineSharesParserAndValidation(t *testing.T) {
	t.Chdir(t.TempDir())
	engine := NewConfigurationEngine(config.NewManager(config.StageBeforeCreate))
	for _, test := range []struct {
		line string
		want error
	}{
		{"CONFGET", ErrWrongArgsCount},
		{"CONFSET PAGESIZE", ErrWrongArgsCount},
		{"CONFLIST extra", ErrWrongArgsCount},
		{"HELP extra", ErrWrongArgsCount},
		{`CONFGET "pagesize`, ErrSyntax},
		{`"CONFGET" pagesize`, ErrSyntax},
		{"CONFGET pagesize;", ErrSyntax},
		{"GET key", ErrUnknownCommand},
		{"PUT key value", ErrUnknownCommand},
		{"ADDNODE example:5001", ErrUnknownCommand},
	} {
		if _, err := engine.Execute(test.line); !errors.Is(err, test.want) {
			t.Errorf("Execute(%q) = %v, want %v", test.line, err, test.want)
		}
	}
	if _, err := engine.Execute("CONFSET PAGESIZE 3000"); err == nil {
		t.Fatal("CONFSET accepted invalid page size")
	}
	if got := executeCommand(t, engine, "CONFGET PAGESIZE"); got != "8192" {
		t.Fatalf("invalid edit changed page size: %q", got)
	}
}

func TestConfigurationHelpOnlyListsAvailableCommands(t *testing.T) {
	engine := NewConfigurationEngine(config.NewManager(config.StageBeforeCreate))
	want := "CONFGET <setting>\nCONFLIST\nCONFSET <setting> <value>\nHELP"
	if got := executeCommand(t, engine, "HELP"); got != want {
		t.Fatalf("HELP = %q, want %q", got, want)
	}
}
