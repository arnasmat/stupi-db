// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package server

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/server/kvpb"
)

func startNode(t *testing.T, dir string) *Server {
	t.Helper()
	server, err := Start(Config{Dir: dir, Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return server
}

func waitForLeader(t *testing.T, server *Server) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !server.Node().Status().IsLeader {
		if time.Now().After(deadline) {
			t.Fatal("node did not become leader")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func execute(t *testing.T, address, line string) *kvpb.ExecuteResponse {
	t.Helper()
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := kvpb.NewKVClient(connection).Execute(ctx, &kvpb.ExecuteRequest{Line: line})
	if err != nil {
		t.Fatalf("Execute(%q) on %s: %v", line, address, err)
	}
	return resp
}

func TestFreshNodeServesWritesOnItsOwn(t *testing.T) {
	server := startNode(t, t.TempDir())
	waitForLeader(t, server)

	if resp := execute(t, server.Address(), "PUT a 1"); resp.GetError() != "" {
		t.Fatalf("PUT failed: %s", resp.GetError())
	}
	if resp := execute(t, server.Address(), "GET a"); resp.GetOutput() != `"1"` {
		t.Fatalf("GET a = %q (error %q), want \"1\"", resp.GetOutput(), resp.GetError())
	}
}

func TestNodeKeepsItsIDAndDataAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	first, err := Start(Config{Dir: dir, Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	waitForLeader(t, first)
	id := first.Node().Status().ID
	if resp := execute(t, first.Address(), "PUT a 1"); resp.GetError() != "" {
		t.Fatal(resp.GetError())
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second := startNode(t, dir)

	if got := second.Node().Status().ID; got != id {
		t.Fatalf("id after restart = %d, want %d", got, id)
	}
	if resp := execute(t, second.Address(), "GET a"); resp.GetOutput() != `"1"` {
		t.Fatalf("GET a after restart = %q (error %q)", resp.GetOutput(), resp.GetError())
	}
}

func TestListeningOnAllInterfacesNeedsAnAdvertisedAddress(t *testing.T) {
	if _, err := Start(Config{Dir: t.TempDir(), Listen: "0.0.0.0:0"}); err == nil {
		t.Fatal("started on 0.0.0.0 without an advertised address; other nodes could not reach it")
	}

	server, err := Start(Config{Dir: t.TempDir(), Listen: "0.0.0.0:0", Advertise: "my-vpn-ip:5001"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close() }()
	if server.Address() != "my-vpn-ip:5001" {
		t.Fatalf("Address = %q, want the advertised one", server.Address())
	}
}

func startTwoNodeCluster(t *testing.T) (leader, follower *Server) {
	t.Helper()
	leader = startNode(t, t.TempDir())
	follower = startNode(t, t.TempDir())
	waitForLeader(t, leader)
	addNode(t, leader, leader.Address(), follower)
	return leader, follower
}

func addNode(t *testing.T, leader *Server, via string, node *Server) {
	t.Helper()
	if resp := execute(t, via, "ADDNODE "+node.Address()); resp.GetError() != "" {
		t.Fatalf("ADDNODE %s failed: %s", node.Address(), resp.GetError())
	}
	id := node.Node().Status().ID
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, isMember := leader.Node().Members()[id]; isMember {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("node %d was never promoted from learner to member", id)
		}
		time.Sleep(10 * time.Millisecond)
	}
	waitForCommit(t, leader)
}

// Members shows a membership change before it is committed, and the leader refuses
// further changes until then. A later entry can only commit after everything before
// it, so a successful write proves the change is committed. Deleting a missing key
// leaves the data untouched.
func waitForCommit(t *testing.T, leader *Server) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp := execute(t, leader.Address(), "DEL commit-barrier")
		if resp.GetError() == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("membership change was never committed: %s", resp.GetError())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFollowerForwardsWritesToTheLeader(t *testing.T) {
	leader, follower := startTwoNodeCluster(t)

	if resp := execute(t, follower.Address(), "PUT a 1"); resp.GetError() != "" {
		t.Fatalf("PUT through the follower failed: %s", resp.GetError())
	}

	if resp := execute(t, leader.Address(), "GET a"); resp.GetOutput() != `"1"` {
		t.Fatalf("GET a on the leader = %q (error %q), want \"1\"", resp.GetOutput(), resp.GetError())
	}
	deadline := time.Now().Add(3 * time.Second)
	for execute(t, follower.Address(), "GET a").GetOutput() != `"1"` {
		if time.Now().After(deadline) {
			t.Fatal("the follower never applied the forwarded write")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFollowerForwardsClusterCommandsToTheLeader(t *testing.T) {
	leader, follower := startTwoNodeCluster(t)
	third := startNode(t, t.TempDir())

	addNode(t, leader, follower.Address(), third)

	if members := leader.Node().Members(); len(members) != 3 {
		t.Fatalf("leader has %d members, want 3", len(members))
	}
}

func TestForwardedCommandIsNotForwardedAgain(t *testing.T) {
	_, follower := startTwoNodeCluster(t)
	connection, err := grpc.NewClient(follower.Address(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()

	resp, err := kvpb.NewKVClient(connection).Execute(context.Background(), &kvpb.ExecuteRequest{Line: "PUT a 1", Forwarded: true})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(resp.GetError(), "not the leader") {
		t.Fatalf("follower answered %+v to an already forwarded write, want a not-the-leader error", resp)
	}
}

func TestNodesListsTheCluster(t *testing.T) {
	leader := startNode(t, t.TempDir())
	follower := startNode(t, t.TempDir())
	waitForLeader(t, leader)
	addNode(t, leader, leader.Address(), follower)

	output := execute(t, leader.Address(), "NODES").GetOutput()

	lines := strings.Split(output, "\n")
	if len(lines) != 2 || !strings.Contains(output, leader.Address()+" leader (this node)") || !strings.Contains(output, follower.Address()+" follower") {
		t.Fatalf("NODES =\n%s\nwant the leader and the follower", output)
	}
}

func TestAdvertisedAddressKeepsTheHostAsWritten(t *testing.T) {
	server := startNodeAt(t, "localhost:0")

	if !strings.HasPrefix(server.Address(), "localhost:") || strings.HasSuffix(server.Address(), ":0") {
		t.Fatalf("Address = %q, want localhost with the bound port", server.Address())
	}
}

func startNodeAt(t *testing.T, listen string) *Server {
	t.Helper()
	server, err := Start(Config{Dir: t.TempDir(), Listen: listen})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return server
}

func TestFollowerForwardsRemoveNodeToTheLeader(t *testing.T) {
	leader, follower := startTwoNodeCluster(t)
	third := startNode(t, t.TempDir())
	addNode(t, leader, leader.Address(), third)
	thirdID := third.Node().Status().ID

	resp := execute(t, follower.Address(), fmt.Sprintf("REMOVENODE %d", thirdID))

	if resp.GetError() != "" || resp.GetOutput() != fmt.Sprintf("node %d removed", thirdID) {
		t.Fatalf("REMOVENODE through the follower = %+v", resp)
	}
	if members := leader.Node().Members(); len(members) != 2 {
		t.Fatalf("leader has %d members after the removal, want 2", len(members))
	}
	if resp := execute(t, follower.Address(), "PUT a 1"); resp.GetError() != "" {
		t.Fatalf("write after the removal: %s", resp.GetError())
	}
}

func TestRemovingTheLeaderIsRefused(t *testing.T) {
	leader, _ := startTwoNodeCluster(t)
	command := fmt.Sprintf("REMOVENODE %d", leader.Node().Status().ID)
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp := execute(t, leader.Address(), command)
		if strings.Contains(resp.GetError(), raft.ErrMembershipChangeActive.Error()) {
			if time.Now().After(deadline) {
				t.Fatalf("membership change did not finish: %s", resp.GetError())
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if !strings.Contains(resp.GetError(), "make another node the leader first") {
			t.Fatalf("REMOVENODE of the leader = %+v, want a refusal", resp)
		}
		return
	}
}

func TestPageSizeIsUsedOnlyWhenCreatingTheDatabase(t *testing.T) {
	dir := t.TempDir()
	first, err := Start(Config{Dir: dir, Listen: "127.0.0.1:0", PageSize: 4096})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := first.replica.PageSize(); err != nil || got != 4096 {
		t.Fatalf("PageSize = %d, %v, want 4096", got, err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Start(Config{Dir: dir, Listen: "127.0.0.1:0", PageSize: 16384})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if got, err := reopened.replica.PageSize(); err != nil || got != 4096 {
		t.Fatalf("PageSize after reopening = %d, %v, want the original 4096", got, err)
	}
}

func startNodeWithPageSize(t *testing.T, pageSize uint32) *Server {
	t.Helper()
	server, err := Start(Config{Dir: t.TempDir(), Listen: "127.0.0.1:0", PageSize: pageSize})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return server
}

func TestAddNodeRefusesADifferentPageSize(t *testing.T) {
	leader := startNodeWithPageSize(t, 4096)
	other := startNodeWithPageSize(t, 16384)
	waitForLeader(t, leader)

	resp := execute(t, leader.Address(), "ADDNODE "+other.Address())
	if !strings.Contains(resp.GetError(), "page size 16384 but the cluster uses 4096") {
		t.Fatalf("ADDNODE error = %q, want a page size mismatch", resp.GetError())
	}
	if members := leader.Node().Members(); len(members) != 1 {
		t.Fatalf("members = %v, want only the leader", members)
	}
}

func TestAddNodeAcceptsTheSamePageSize(t *testing.T) {
	leader := startNodeWithPageSize(t, 4096)
	other := startNodeWithPageSize(t, 4096)
	waitForLeader(t, leader)

	if resp := execute(t, leader.Address(), "ADDNODE "+other.Address()); resp.GetError() != "" {
		t.Fatalf("ADDNODE failed: %s", resp.GetError())
	}
}
