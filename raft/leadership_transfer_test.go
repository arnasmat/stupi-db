// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package raft

import (
	"errors"
	"slices"
	"testing"

	"github.com/arnasmat/stupi-db/wal"
)

func mustCampaign(t *testing.T, node *Node) {
	t.Helper()
	if err := campaign(node); err != nil {
		t.Fatal(err)
	}
	if !node.Status().IsLeader {
		t.Fatalf("node %d did not win its election", node.id)
	}
}

func TestTransferLeadershipHandsOverToTarget(t *testing.T) {
	cluster := newTestCluster(3)
	oldLeader := cluster.nodes[1]
	mustCampaign(t, oldLeader)
	mustPropose(t, oldLeader, "a")

	if err := oldLeader.TransferLeadership(2); err != nil {
		t.Fatal(err)
	}

	newLeader := cluster.nodes[2]
	if status := newLeader.Status(); !status.IsLeader || status.Term != 2 {
		t.Fatalf("target status = %+v, want leader in term 2", status)
	}
	if oldLeader.Status().IsLeader || oldLeader.leaderID != 2 {
		t.Fatalf("old leader: role %v, leaderID %d; want a follower of node 2", oldLeader.role, oldLeader.leaderID)
	}
	mustPropose(t, newLeader, "b")
	if _, err := oldLeader.Propose(wal.EntryPut, []byte("c"), nil); !errors.Is(err, ErrNotLeader) {
		t.Fatalf("old leader Propose err = %v, want ErrNotLeader", err)
	}
}

func TestTransferLeadershipCatchesUpALaggingTarget(t *testing.T) {
	cluster := newTestCluster(3)
	oldLeader := cluster.nodes[1]
	mustCampaign(t, oldLeader)
	cluster.transport.Disconnect(2)
	mustPropose(t, oldLeader, "a")
	mustPropose(t, oldLeader, "b")
	cluster.transport.Reconnect(2)

	if err := oldLeader.TransferLeadership(2); err != nil {
		t.Fatalf("transfer to a lagging but reachable node: %v", err)
	}

	if !cluster.nodes[2].Status().IsLeader {
		t.Fatal("node 2 is not the leader")
	}
	if got, want := logOf(cluster.nodes[2])[:3], logOf(oldLeader)[:3]; !slices.Equal(got, want) {
		t.Fatalf("new leader log starts %v, want the old leader's %v", got, want)
	}
}

func TestTransferToUnreachableTargetKeepsTheLeader(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.nodes[1]
	mustCampaign(t, leader)
	cluster.transport.Disconnect(2)

	err := leader.TransferLeadership(2)

	if !errors.Is(err, ErrTransferFailed) {
		t.Fatalf("err = %v, want ErrTransferFailed", err)
	}
	if status := leader.Status(); !status.IsLeader || status.Term != 1 {
		t.Fatalf("status = %+v, want still leader in term 1", status)
	}
	mustPropose(t, leader, "a")
}

func TestTransferLeadershipRejectsBadRequests(t *testing.T) {
	cluster := newTestCluster(3)
	leader := cluster.nodes[1]
	mustCampaign(t, leader)

	if err := cluster.nodes[2].TransferLeadership(3); !errors.Is(err, ErrNotLeader) {
		t.Errorf("transfer on a follower: err = %v, want ErrNotLeader", err)
	}
	if err := leader.TransferLeadership(9); !errors.Is(err, ErrTransferFailed) {
		t.Errorf("transfer to an unknown node: err = %v, want ErrTransferFailed", err)
	}
	if err := leader.TransferLeadership(1); err != nil {
		t.Errorf("transfer to itself: err = %v, want nil", err)
	}
	if status := leader.Status(); !status.IsLeader || status.Term != 1 {
		t.Fatalf("status = %+v, want still leader in term 1", status)
	}
}

type proposesDuringTransferTransport struct {
	inner      Transport
	leader     *Node
	proposeErr error
}

func (transport *proposesDuringTransferTransport) AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error) {
	return transport.inner.AppendEntries(peerID, req)
}

func (transport *proposesDuringTransferTransport) RequestVote(peerID int, req RequestVoteRequest) (RequestVoteResponse, error) {
	return transport.inner.RequestVote(peerID, req)
}

func (transport *proposesDuringTransferTransport) TimeoutNow(peerID int, req TimeoutNowRequest) error {
	_, transport.proposeErr = transport.leader.Propose(wal.EntryPut, []byte("during"), []byte("transfer"))
	return transport.inner.TimeoutNow(peerID, req)
}

func TestLeaderRefusesWritesDuringTransfer(t *testing.T) {
	memory := NewMemoryTransport()
	proposing := &proposesDuringTransferTransport{inner: memory}
	leader := mustNode(NewNode(1, "", proposing, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0))
	proposing.leader = leader
	memory.Register(leader)
	for _, id := range []int{2, 3} {
		memory.Register(mustNode(NewNode(id, "", memory, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0)))
	}
	mustCampaign(t, leader)

	if err := leader.TransferLeadership(2); err != nil {
		t.Fatal(err)
	}

	if !errors.Is(proposing.proposeErr, ErrNotLeader) {
		t.Fatalf("Propose during transfer err = %v, want ErrNotLeader", proposing.proposeErr)
	}
}

func TestTimeoutNowIsIgnoredUnlessFromTheCurrentTerm(t *testing.T) {
	cluster := newTestCluster(3)
	mustCampaign(t, cluster.nodes[1])
	follower := cluster.nodes[2]

	if err := follower.HandleTimeoutNow(TimeoutNowRequest{Term: 0, LeaderID: 1}); err != nil {
		t.Fatal(err)
	}

	if status := follower.Status(); status.IsLeader || status.Term != 1 {
		t.Fatalf("status = %+v, want a follower still in term 1", status)
	}
}

type ignoresTimeoutNowTransport struct {
	inner Transport
}

func (transport *ignoresTimeoutNowTransport) AppendEntries(peerID int, req AppendEntriesRequest) (AppendEntriesResponse, error) {
	return transport.inner.AppendEntries(peerID, req)
}

func (transport *ignoresTimeoutNowTransport) RequestVote(peerID int, req RequestVoteRequest) (RequestVoteResponse, error) {
	return transport.inner.RequestVote(peerID, req)
}

func (transport *ignoresTimeoutNowTransport) TimeoutNow(int, TimeoutNowRequest) error {
	return nil
}

func TestTransferFailsWhenTheTargetDoesNotTakeOver(t *testing.T) {
	memory := NewMemoryTransport()
	leader := mustNode(NewNode(1, "", &ignoresTimeoutNowTransport{inner: memory}, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0))
	memory.Register(leader)
	for _, id := range []int{2, 3} {
		memory.Register(mustNode(NewNode(id, "", memory, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0)))
	}
	mustCampaign(t, leader)

	err := leader.TransferLeadership(2)

	if !errors.Is(err, ErrTransferFailed) {
		t.Fatalf("err = %v, want ErrTransferFailed because node 2 never started an election", err)
	}
	if !leader.Status().IsLeader {
		t.Fatal("leader stepped down although nobody took over")
	}
	mustPropose(t, leader, "a")
}

type losesTimeoutNowReply struct {
	*MemoryTransport
}

func (transport losesTimeoutNowReply) TimeoutNow(peerID int, req TimeoutNowRequest) error {
	if err := transport.MemoryTransport.TimeoutNow(peerID, req); err != nil {
		return err
	}
	return ErrUnreachable
}

func TestTransferSucceedsWhenTheReplyIsLostAfterTheTargetTookOver(t *testing.T) {
	memory := NewMemoryTransport()
	leader := mustNode(NewNode(1, "", losesTimeoutNowReply{memory}, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0))
	memory.Register(leader)
	for _, id := range []int{2, 3} {
		memory.Register(mustNode(NewNode(id, "", memory, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0)))
	}
	mustCampaign(t, leader)

	if err := leader.TransferLeadership(2); err != nil {
		t.Fatalf("node 2 took over but the transfer reported %v", err)
	}
	if leader.Status().LeaderID != 2 {
		t.Fatalf("old leader follows node %d, want 2", leader.Status().LeaderID)
	}
}

func TestTransferFailsWhenTheTargetWinsButNeverReachesTheOldLeader(t *testing.T) {
	memory := NewMemoryTransport()
	leader := mustNode(NewNode(1, "", memory, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0))
	memory.Register(leader)
	targetTransport := &dropsAppends{MemoryTransport: memory}
	memory.Register(mustNode(NewNode(2, "", targetTransport, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0)))
	memory.Register(mustNode(NewNode(3, "", memory, newFakeStateMachine(), newFakeLogStore(), clusterStateStore(1, 2, 3), 0)))
	mustCampaign(t, leader)
	targetTransport.dropping.Store(true)

	err := leader.TransferLeadership(2)

	if !errors.Is(err, ErrTransferFailed) {
		t.Fatalf("err = %v, want ErrTransferFailed because node 1 never heard from node 2 as leader", err)
	}
	if leader.Status().IsLeader {
		t.Fatal("node 1 still leads although node 2 started a newer term")
	}
}
