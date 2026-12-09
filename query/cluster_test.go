// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package query

import (
	"errors"
	"testing"
)

type clusterStorage struct {
	Storage
	added    string
	removed  int
	failWith error
	nodes    []NodeInfo
}

func (storage *clusterStorage) AddNode(address string) (int, error) {
	storage.added = address
	return 7, storage.failWith
}

func (storage *clusterStorage) RemoveNode(nodeID int) error {
	storage.removed = nodeID
	return storage.failWith
}

func (storage *clusterStorage) Nodes() []NodeInfo {
	return storage.nodes
}

func TestAddNodeCommand(t *testing.T) {
	storage := &clusterStorage{}

	output, err := NewEngine(storage).Execute("ADDNODE localhost:5002")

	if want := "node 7 added as a learner, it gets a vote once it has caught up (see NODES)"; err != nil || output != want {
		t.Fatalf("Execute = (%q, %v), want %q", output, err, want)
	}
	if storage.added != "localhost:5002" {
		t.Fatalf("added %q, want localhost:5002", storage.added)
	}
}

func TestAddNodeCommandReportsFailure(t *testing.T) {
	failure := errors.New("node has data")

	if _, err := NewEngine(&clusterStorage{failWith: failure}).Execute("addnode x:1"); !errors.Is(err, failure) {
		t.Fatalf("err = %v, want the AddNode error", err)
	}
}

func TestNodesCommandListsMembers(t *testing.T) {
	storage := &clusterStorage{nodes: []NodeInfo{
		{ID: 1, Address: "a:1", IsLeader: true},
		{ID: 2, Address: "b:2", IsSelf: true},
	}}

	output, err := NewEngine(storage).Execute("NODES")

	want := "1 a:1 leader\n2 b:2 follower (this node)"
	if err != nil || output != want {
		t.Fatalf("Execute = (%q, %v), want %q", output, err, want)
	}
}

func TestClusterCommandsNeedAClusterStorage(t *testing.T) {
	engine := NewEngine(nil)
	for _, line := range []string{"ADDNODE x:1", "REMOVENODE 2", "NODES"} {
		if _, err := engine.Execute(line); err == nil {
			t.Fatalf("Execute(%q) on plain storage succeeded", line)
		}
	}
}

func TestRemoveNodeCommand(t *testing.T) {
	storage := &clusterStorage{}

	output, err := NewEngine(storage).Execute("REMOVENODE 42")

	if err != nil || output != "node 42 removed" || storage.removed != 42 {
		t.Fatalf("Execute = (%q, %v), removed %d; want node 42 removed", output, err, storage.removed)
	}
}

func TestRemoveNodeCommandNeedsANumber(t *testing.T) {
	storage := &clusterStorage{}

	if _, err := NewEngine(storage).Execute("REMOVENODE abc"); err == nil {
		t.Fatal("REMOVENODE abc succeeded")
	}
	if storage.removed != 0 {
		t.Fatalf("removed node %d for an invalid id", storage.removed)
	}
}

func TestRemoveNodeCommandReportsFailure(t *testing.T) {
	failure := errors.New("cannot remove the leader")

	if _, err := NewEngine(&clusterStorage{failWith: failure}).Execute("removenode 1"); !errors.Is(err, failure) {
		t.Fatalf("err = %v, want the RemoveNode error", err)
	}
}
