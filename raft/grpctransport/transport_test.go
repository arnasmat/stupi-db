// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package grpctransport

import (
	"bytes"
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/arnasmat/stupi-db/bplustreestore"
	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/raft/raftpb"
	"github.com/arnasmat/stupi-db/replicated"
	"github.com/arnasmat/stupi-db/wal"
)

type testNode struct {
	replica *replicated.Replica
	server  *grpc.Server
	address string
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return listener
}

func startNode(t *testing.T, id int, listener net.Listener) testNode {
	t.Helper()
	client := NewClient()
	t.Cleanup(func() { _ = client.Close() })

	dir := t.TempDir()
	store, err := bplustreestore.Create(dir, 8192)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	log, _, err := wal.Open(filepath.Join(dir, "wal.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })

	address := listener.Addr().String()
	replica, err := replicated.NewReplica(id, address, client, store, log, raft.NewFileStateStore(filepath.Join(dir, "raft-state.json")))
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	Register(server, replica.Node())
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return testNode{replica: replica, server: server, address: address}
}

func startSingleNodes(t *testing.T, count int) []testNode {
	t.Helper()
	nodes := make([]testNode, 0, count)
	for id := 1; id <= count; id++ {
		nodes = append(nodes, startNode(t, id, listen(t)))
	}
	return nodes
}

func startCluster(t *testing.T, size int) []testNode {
	t.Helper()
	nodes := startSingleNodes(t, size)
	electLeader(t, nodes[0])
	for _, node := range nodes[1:] {
		addMember(t, nodes[0], node)
	}
	return nodes
}

func addMember(t *testing.T, leader, node testNode) {
	t.Helper()
	id, err := leader.replica.Node().AddMember(node.address)
	if err != nil {
		t.Fatalf("AddMember(%s): %v", node.address, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, isMember := leader.replica.Node().Members()[id]; isMember {
			return
		}
		if err := leader.replica.Node().Heartbeat(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("node %d was never promoted from learner to member", id)
}

func electLeader(t *testing.T, nodes ...testNode) testNode {
	t.Helper()
	raftNodes := make([]*raft.Node, 0, len(nodes))
	for _, node := range nodes {
		raftNodes = append(raftNodes, node.replica.Node())
	}
	leader, err := tickUntilLeader(raftNodes...)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		if node.replica.Node() == leader {
			return node
		}
	}
	panic("unreachable")
}

func tickUntilLeader(nodes ...*raft.Node) (*raft.Node, error) {
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	defer func() {
		cancel()
		running.Wait()
	}()
	ticks := make([]chan time.Time, len(nodes))
	for i, node := range nodes {
		ticks[i] = make(chan time.Time)
		running.Go(func() { node.Run(ctx, ticks[i]) })
	}
	for range 1000 {
		for i, node := range nodes {
			if node.Status().IsLeader {
				return node, nil
			}
			ticks[i] <- time.Time{}
		}
	}
	return nil, errors.New("no node became leader")
}

func wantValue(t *testing.T, node testNode, key, want string) {
	t.Helper()
	got, found, err := node.replica.Get([]byte(key))
	if err != nil || !found || !bytes.Equal(got, []byte(want)) {
		t.Fatalf("Get(%q) = (%q, %v, %v), want %q", key, got, found, err, want)
	}
}

func TestEntriesSurviveConversion(t *testing.T) {
	req := raft.AppendEntriesRequest{Entries: []wal.Entry{
		{Index: 1, Term: 1, Type: wal.EntryNoop},
		{Index: 2, Term: 1, Type: wal.EntryPut, Key: []byte("k"), Value: []byte{0, 1, 255}},
		{Index: 3, Term: 2, Type: wal.EntryDelete, Key: []byte("k")},
	}}

	got, err := entriesFromProto(appendEntriesRequestToProto(req).GetEntries())
	if err != nil {
		t.Fatal(err)
	}

	for i, want := range req.Entries {
		if got[i].Index != want.Index || got[i].Term != want.Term || got[i].Type != want.Type ||
			!bytes.Equal(got[i].Key, want.Key) || !bytes.Equal(got[i].Value, want.Value) {
			t.Errorf("entry %d = %+v, want %+v", i, got[i], want)
		}
	}
}

func TestEntryTypeOutOfRangeIsRejected(t *testing.T) {
	if _, err := entriesFromProto([]*raftpb.Entry{{Index: 1, Type: 300}}); err == nil {
		t.Fatal("type 300 accepted, want an error instead of truncating it to a uint8")
	}
}

func TestWritesReplicateOverGRPC(t *testing.T) {
	nodes := startCluster(t, 3)

	if err := nodes[0].replica.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := nodes[0].replica.Node().Heartbeat(); err != nil {
		t.Fatal(err)
	}

	for _, node := range nodes {
		wantValue(t, node, "a", "1")
	}
}

func TestUnreachablePeerReturnsErrUnreachable(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	client := NewClient()
	client.SetPeerAddresses(map[int]string{2: address})
	defer func() { _ = client.Close() }()

	_, err = client.AppendEntries(2, raft.AppendEntriesRequest{Term: 1, LeaderID: 1})

	if !errors.Is(err, raft.ErrUnreachable) {
		t.Fatalf("err = %v, want ErrUnreachable", err)
	}
}

func TestNewLeaderTakesOverWhenTheOldOneStops(t *testing.T) {
	nodes := startCluster(t, 3)
	if err := nodes[0].replica.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatal(err)
	}

	nodes[0].server.Stop()
	newLeader := electLeader(t, nodes[1], nodes[2])

	if err := newLeader.replica.Put([]byte("b"), []byte("2")); err != nil {
		t.Fatalf("write on the new leader: %v", err)
	}
	if err := newLeader.replica.Node().Heartbeat(); err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes[1:] {
		wantValue(t, node, "a", "1")
		wantValue(t, node, "b", "2")
	}
}

func TestLeadershipTransferOverGRPC(t *testing.T) {
	nodes := startCluster(t, 3)

	if err := nodes[0].replica.Node().TransferLeadership(2); err != nil {
		t.Fatal(err)
	}

	if !nodes[1].replica.Node().Status().IsLeader {
		t.Fatal("node 2 is not the leader after the transfer")
	}
	if nodes[0].replica.Node().Status().IsLeader {
		t.Fatal("node 1 is still the leader after the transfer")
	}
}

func TestSingleNodesJoinIntoOneClusterOverGRPC(t *testing.T) {
	nodes := startSingleNodes(t, 3)
	electLeader(t, nodes[0])
	if err := nodes[0].replica.Put([]byte("before"), []byte("1")); err != nil {
		t.Fatal(err)
	}

	for _, node := range nodes[1:] {
		addMember(t, nodes[0], node)
	}
	if err := nodes[0].replica.Put([]byte("after"), []byte("2")); err != nil {
		t.Fatal(err)
	}
	if err := nodes[0].replica.Node().Heartbeat(); err != nil {
		t.Fatal(err)
	}

	for _, node := range nodes {
		wantValue(t, node, "before", "1")
		wantValue(t, node, "after", "2")
		if got := len(node.replica.Node().Members()); got != 3 {
			t.Fatalf("node %d knows %d members, want 3", node.replica.Node().Status().ID, got)
		}
	}
}

func TestJoinedNodesElectANewLeaderOverGRPC(t *testing.T) {
	nodes := startCluster(t, 3)

	nodes[0].server.Stop()
	newLeader := electLeader(t, nodes[1], nodes[2])

	if err := newLeader.replica.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatalf("write after losing the first leader: %v", err)
	}
}

func TestJoinRefusesANodeWithDataOverGRPC(t *testing.T) {
	nodes := startSingleNodes(t, 2)
	electLeader(t, nodes[0])
	electLeader(t, nodes[1])
	if err := nodes[1].replica.Put([]byte("own"), []byte("data")); err != nil {
		t.Fatal(err)
	}

	_, err := nodes[0].replica.Node().AddMember(nodes[1].address)

	if err == nil || !strings.Contains(err.Error(), "already has data") {
		t.Fatalf("AddMember = %v, want an error saying the node already has data", err)
	}
}

func TestJoinUnreachableAddressOverGRPC(t *testing.T) {
	nodes := startSingleNodes(t, 1)
	electLeader(t, nodes[0])
	closed := listen(t)
	address := closed.Addr().String()
	_ = closed.Close()

	_, err := nodes[0].replica.Node().AddMember(address)

	if !errors.Is(err, raft.ErrUnreachable) {
		t.Fatalf("AddMember = %v, want ErrUnreachable", err)
	}
}

func TestSetPeerAddressesDropsPeersNoLongerListed(t *testing.T) {
	nodes := startSingleNodes(t, 1)
	client := NewClient()
	defer func() { _ = client.Close() }()
	client.SetPeerAddresses(map[int]string{1: nodes[0].address})
	if _, err := client.AppendEntries(1, raft.AppendEntriesRequest{Term: 1, LeaderID: 2}); err != nil {
		t.Fatalf("listed peer: %v", err)
	}

	client.SetPeerAddresses(map[int]string{})

	if _, err := client.AppendEntries(1, raft.AppendEntriesRequest{Term: 1, LeaderID: 2}); !errors.Is(err, raft.ErrUnreachable) {
		t.Fatalf("dropped peer: err = %v, want ErrUnreachable", err)
	}
	if len(client.peers) != 0 {
		t.Fatalf("client still holds %d connections", len(client.peers))
	}
}

func TestPreVoteSurvivesConversion(t *testing.T) {
	req := raft.RequestVoteRequest{Term: 4, CandidateID: 2, LastLogIndex: 9, LastLogTerm: 3, PreVote: true}

	if got := requestVoteRequestFromProto(requestVoteRequestToProto(req)); got != req {
		t.Fatalf("round trip = %+v, want %+v", got, req)
	}
}

func TestAppendEntriesTimeoutGrowsWithBatchSize(t *testing.T) {
	if got := appendEntriesTimeout(nil); got != requestTimeout {
		t.Fatalf("heartbeat timeout = %v, want %v", got, requestTimeout)
	}
	entries := []wal.Entry{
		{Key: []byte("k"), Value: bytes.Repeat([]byte("v"), minBytesPerSecond/2-1)},
		{Key: []byte("k"), Value: bytes.Repeat([]byte("v"), minBytesPerSecond/2-1)},
	}
	if got, want := appendEntriesTimeout(entries), requestTimeout+time.Second; got != want {
		t.Fatalf("timeout for a 1 MB batch = %v, want %v", got, want)
	}
}
