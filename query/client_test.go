package query

import (
	"errors"
	"strings"
	"testing"
)

func TestClientConfigurationUsesSharedHandlers(t *testing.T) {
	var enabled bool
	engine := NewClientEngine(&enabled)
	for _, step := range []struct{ line, want string }{
		{"CONFGET NO_WRITE_RESPONSE", "false"},
		{`confset "no_write_response" "true"`, ""},
		{"CONFGET NO_WRITE_RESPONSE", "true"},
	} {
		output, handled, err := engine.ExecuteConfiguration(step.line)
		if err != nil || !handled || output != step.want {
			t.Fatalf("ExecuteConfiguration(%q) = (%q, %t, %v)", step.line, output, handled, err)
		}
	}
	if output, handled, err := engine.ExecuteConfiguration("CONFLIST"); err != nil || !handled || !strings.HasPrefix(output, "NO_WRITE_RESPONSE=true\t") {
		t.Fatalf("CONFLIST = (%q, %t, %v)", output, handled, err)
	}
	for _, line := range []string{"CONFGET PAGESIZE", "CONFSET PAGESIZE 4096", "GET key", "HELP", "NODES"} {
		if _, handled, err := engine.ExecuteConfiguration(line); handled || err != nil {
			t.Fatalf("remote command %q intercepted: handled=%t, err=%v", line, handled, err)
		}
	}
	if _, handled, err := engine.ExecuteConfiguration("CONFSET NO_WRITE_RESPONSE"); !handled || !errors.Is(err, ErrWrongArgsCount) {
		t.Fatalf("missing value: handled=%t, err=%v", handled, err)
	}
}

func TestWriteClassificationUsesCommandRegistry(t *testing.T) {
	engine := NewEngine(nil)
	for _, line := range []string{"PUT key value", `put "some key" "some value"`, "DEL key"} {
		if !engine.IsWrite(line) {
			t.Errorf("%q not classified as a write", line)
		}
	}
	for _, line := range []string{"GET key", "CONFSET NO_WRITE_RESPONSE true", "ADDNODE node:6969", "HELP", `"PUT" key value`, "BOGUS"} {
		if engine.IsWrite(line) {
			t.Errorf("%q incorrectly classified as a write", line)
		}
	}
}
