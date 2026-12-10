// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package server

import (
	"testing"
	"time"
)

func waitForOutput(t *testing.T, server *Server, line, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp := execute(t, server.Address(), line)
		if resp.GetError() == "" && resp.GetOutput() == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s = %q (error %q), want %q", line, resp.GetOutput(), resp.GetError(), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAliasCreatedThroughAFollowerWorksOnEveryNode(t *testing.T) {
	leader, follower := startTwoNodeCluster(t)

	if resp := execute(t, follower.Address(), `ALIAS me "user:42"`); resp.GetError() != "" {
		t.Fatalf("ALIAS through the follower failed: %s", resp.GetError())
	}
	waitForOutput(t, leader, "ALIASES", `"me" = "user:42"`)
	waitForOutput(t, follower, "ALIASES", `"me" = "user:42"`)

	if resp := execute(t, follower.Address(), "PUT $me hello"); resp.GetError() != "" {
		t.Fatalf("PUT $me through the follower failed: %s", resp.GetError())
	}
	waitForOutput(t, leader, "GET user:42", `"hello"`)
	waitForOutput(t, follower, "GET $me", `"hello"`)

	if resp := execute(t, follower.Address(), "UNALIAS me"); resp.GetOutput() != "DELETED" {
		t.Fatalf("UNALIAS through the follower = %+v, want DELETED", resp)
	}
	waitForOutput(t, follower, "ALIASES", "NO ALIASES")
}
