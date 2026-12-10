// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package query

import (
	"errors"
	"testing"
)

func TestHelpCommand(t *testing.T) {
	engine := NewEngine(nil)
	want := "ADDNODE <address>\nALIAS <name> <target>\nALIASES\nCLEAR\nCONFGET <setting>\nCONFLIST\nCONFSET <setting> <value>\nCONTINUE <cursor>\nDEL <key>\nGET <key>\nGETRANGE <start> <end>\nHELP\nLEADER <node>\nNODES\nPUT <key> <value>\nREMOVENODE <node>\nTRAVERSE <start> <page-size>\nUNALIAS <name>"
	for _, name := range []string{"HELP", "help", "HeLp"} {
		output, err := engine.Execute(name)
		if err != nil || output != want {
			t.Fatalf("Execute(%q) = (%q, %v), want %q", name, output, err, want)
		}
	}
}

func TestHelpRejectsArguments(t *testing.T) {
	engine := NewEngine(nil)
	if _, err := engine.Execute("HELP GET"); !errors.Is(err, ErrWrongArgsCount) {
		t.Fatalf("error = %v, want ErrWrongArgsCount", err)
	}
}
