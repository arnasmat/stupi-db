// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package main

import (
	"bytes"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/arnasmat/stupi-db/server"
)

func startNode(t *testing.T) *server.Server {
	t.Helper()
	node, err := server.Start(server.Config{Dir: t.TempDir(), Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = node.Close() })
	return node
}

func waitForLeader(t *testing.T, node *server.Server) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !node.Node().Status().IsLeader {
		if time.Now().After(deadline) {
			t.Fatal("node did not become leader")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForMember(t *testing.T, leader, node *server.Server) {
	t.Helper()
	id := node.Node().Status().ID
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, isMember := leader.Node().Members()[id]; isMember {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("node %d was never promoted from learner to member", id)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func runLines(t *testing.T, address string, lines ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := runCLI(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, address); err != nil {
		t.Fatalf("runCLI: %v\noutput: %s", err, out.String())
	}
	return out.String()
}

func TestCLIRunsCommandsOnANode(t *testing.T) {
	node := startNode(t)
	waitForLeader(t, node)

	output := runLines(t, node.Address(), "PUT a 1", "GET a", "CLEAR", "GET missing")

	for _, want := range []string{"OK", `"1"`, "\033[2J\033[H", "NOT FOUND"} {
		if !strings.Contains(output, want) {
			t.Fatalf("output missing %q:\n%s", want, output)
		}
	}
}

func TestCLIPromptShowsTheNode(t *testing.T) {
	node := startNode(t)

	output := runLines(t, node.Address(), "exit")

	if !strings.HasPrefix(output, node.Address()+"> ") {
		t.Fatalf("output = %q, want the prompt to name %s", output, node.Address())
	}
}

func TestCLIFailsClearlyWhenNothingListens(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()

	err = runCLI(strings.NewReader(""), &bytes.Buffer{}, address)

	if err == nil || !strings.Contains(err.Error(), "cannot connect to "+address) {
		t.Fatalf("err = %v, want a cannot-connect error naming %s", err, address)
	}
}

func TestCLIBuildsAClusterAndWritesThroughAFollower(t *testing.T) {
	first, second, third := startNode(t), startNode(t), startNode(t)
	waitForLeader(t, first)

	output := ""
	for _, node := range []*server.Server{second, third} {
		output += runLines(t, first.Address(), "ADDNODE "+node.Address())
		waitForMember(t, first, node)
	}
	output += runLines(t, first.Address(), "NODES")
	if strings.Count(output, "added") != 2 || strings.Count(output, "follower") != 2 {
		t.Fatalf("building the cluster printed:\n%s", output)
	}

	output = runLines(t, third.Address(), "PUT a 1", "GET a")

	if !strings.Contains(output, "OK") {
		t.Fatalf("write through a follower printed:\n%s\nwant OK", output)
	}
	if strings.Contains(output, first.Address()) {
		t.Fatalf("output:\n%s\nwant the CLI to stay on the follower it connected to", output)
	}
}

func TestCLIRefusesToAddANodeWithData(t *testing.T) {
	first, second := startNode(t), startNode(t)
	waitForLeader(t, first)
	waitForLeader(t, second)
	runLines(t, second.Address(), "PUT own data")

	output := runLines(t, first.Address(), "ADDNODE "+second.Address())

	if !strings.Contains(output, "already has data") {
		t.Fatalf("output:\n%s\nwant an error that the node already has data", output)
	}
}
