package raft

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/arnasmat/stupi-db/wal"
)

var (
	ErrNotEmpty               = errors.New("raft: node already has data, only an empty node can join a cluster")
	ErrMembershipChangeActive = errors.New("raft: another membership change is still in progress")
)

// MembershipTransport is a Transport that can also reach nodes that are not members yet.
type MembershipTransport interface {
	Transport
	Join(address string, req JoinRequest) (JoinResponse, error)
	SetPeerAddresses(addresses map[int]string)
}

type member struct {
	ID      int
	Address string
}

// Members returns the current cluster configuration: node id -> address.
func (node *Node) Members() map[int]string {
	node.mu.Lock()
	defer node.mu.Unlock()
	return maps.Clone(node.members)
}

// AddMember adds the empty node listening on address to the cluster and returns its id.
// The node is caught up first and becomes a voting member once the new configuration commits.
func (node *Node) AddMember(address string) (int, error) {
	node.mu.Lock()
	defer node.mu.Unlock()

	transport, ok := node.transport.(MembershipTransport)
	if !ok {
		return 0, errors.New("raft: transport cannot add members")
	}
	if node.role != leader || node.transferringTo != nobody {
		return 0, ErrNotLeader
	}
	if node.changingMembers || node.configIndex > node.commitIndex {
		return 0, ErrMembershipChangeActive
	}
	for id, memberAddress := range node.members {
		if memberAddress == address {
			return 0, fmt.Errorf("raft: %s is already node %d of this cluster", address, id)
		}
	}
	node.changingMembers = true
	defer func() { node.changingMembers = false }()

	term := node.currentTerm
	req := JoinRequest{Term: term, LeaderID: node.id}
	node.mu.Unlock()
	resp, err := transport.Join(address, req)
	node.mu.Lock()
	if err != nil {
		return 0, fmt.Errorf("raft: %s cannot join: %w", address, err)
	}
	if node.role != leader || node.currentTerm != term {
		return 0, ErrNotLeader
	}
	newID := resp.NodeID
	if _, taken := node.members[newID]; taken || newID == nobody {
		return 0, fmt.Errorf("raft: node id %d is already used in this cluster, delete the new node's data and restart it", newID)
	}

	node.learners[newID] = address
	node.nextIndex[newID] = node.lastIndex() + 1
	node.matchIndex[newID] = 0
	node.syncTransportPeers()
	defer func() {
		delete(node.learners, newID)
		node.syncTransportPeers()
	}()

	if err := node.catchUp(newID, term); err != nil {
		return 0, err
	}

	members := maps.Clone(node.members)
	members[newID] = address
	index, err := node.appendConfig(members)
	if err != nil {
		return 0, err
	}
	if err := node.replicateAndCommit(); err != nil {
		return 0, err
	}
	if node.role != leader || node.currentTerm != term {
		return 0, ErrNotLeader
	}
	if node.commitIndex < index {
		return 0, ErrNotConfirmedByMajority
	}
	return newID, nil
}

func (node *Node) catchUp(peerID int, term uint64) error {
	for node.matchIndex[peerID] < node.lastIndex() {
		before := node.matchIndex[peerID]
		node.replicateTo(peerID)
		if node.role != leader || node.currentTerm != term {
			return ErrNotLeader
		}
		if node.matchIndex[peerID] == before {
			return fmt.Errorf("raft: node %d stopped responding while catching up", peerID)
		}
	}
	return nil
}

func (node *Node) appendConfig(members map[int]string) (uint64, error) {
	value, err := encodeMembers(members)
	if err != nil {
		return 0, err
	}
	entry := wal.Entry{Index: node.lastIndex() + 1, Term: node.currentTerm, Type: wal.EntryConfig, Value: value}
	if err := node.logStore.Append(entry); err != nil {
		return 0, fmt.Errorf("raft: store config entry %d: %w", entry.Index, err)
	}
	node.log = append(node.log, entry)
	return entry.Index, node.reloadMembers()
}

// HandleJoin prepares an empty node to be added to the cluster of the leader sending req.
func (node *Node) HandleJoin(req JoinRequest) (JoinResponse, error) {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.lastIndex() != 0 {
		return JoinResponse{}, fmt.Errorf("%w (it has %d log entries)", ErrNotEmpty, node.lastIndex())
	}
	// The node has no history, so its old term and vote matter to nobody else.
	if err := node.termStore.Save(0, nobody); err != nil {
		return JoinResponse{}, fmt.Errorf("raft: reset term: %w", err)
	}
	node.currentTerm = 0
	node.votedFor = nobody
	node.role = follower
	node.leaderID = nobody
	node.joining = true
	node.resetElectionTimer()
	return JoinResponse{NodeID: node.id}, node.reloadMembers()
}

// reloadMembers sets the configuration from the newest config entry in the log.
// A log without one belongs to a cluster of just this node, unless the node is joining another cluster.
func (node *Node) reloadMembers() error {
	node.members = maps.Clone(node.initialMembers)
	node.configIndex = 0
	if node.joining {
		node.members = map[int]string{}
	}
	for _, entry := range slices.Backward(node.log) {
		if entry.Type != wal.EntryConfig {
			continue
		}
		members, err := decodeMembers(entry.Value)
		if err != nil {
			return fmt.Errorf("raft: config entry %d: %w", entry.Index, err)
		}
		node.members = members
		node.configIndex = entry.Index
		break
	}
	node.syncTransportPeers()
	return nil
}

func (node *Node) syncTransportPeers() {
	transport, ok := node.transport.(MembershipTransport)
	if !ok {
		return
	}
	addresses := make(map[int]string)
	for _, id := range node.replicationTargets() {
		address, isMember := node.members[id]
		if !isMember {
			address = node.learners[id]
		}
		if address != "" {
			addresses[id] = address
		}
	}
	transport.SetPeerAddresses(addresses)
}

func (node *Node) isMember() bool {
	_, ok := node.members[node.id]
	return ok
}

// peers are the other voting members.
func (node *Node) peers() []int {
	var peers []int
	for id := range node.members {
		if id != node.id {
			peers = append(peers, id)
		}
	}
	slices.Sort(peers)
	return peers
}

// replicationTargets are the peers plus nodes being caught up before they join.
func (node *Node) replicationTargets() []int {
	targets := node.peers()
	for id := range node.learners {
		targets = append(targets, id)
	}
	return targets
}

func encodeMembers(members map[int]string) ([]byte, error) {
	list := make([]member, 0, len(members))
	for _, id := range slices.Sorted(maps.Keys(members)) {
		list = append(list, member{ID: id, Address: members[id]})
	}
	return json.Marshal(list)
}

func decodeMembers(value []byte) (map[int]string, error) {
	var list []member
	if err := json.Unmarshal(value, &list); err != nil {
		return nil, err
	}
	members := make(map[int]string, len(list))
	for _, m := range list {
		members[m.ID] = m.Address
	}
	return members, nil
}
