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
	ErrRemovingLeader         = errors.New("raft: cannot remove the leader, make another node the leader first")
	ErrCannotKeepUp           = errors.New("raft: the new node cannot keep up with the writes, try again when the cluster is less busy")
)

type MembershipTransport interface {
	Transport
	Join(address string, req JoinRequest) (JoinResponse, error)
	SetPeerAddresses(addresses map[int]string)
}

type member struct {
	ID      int
	Address string
}

func (node *Node) Members() map[int]string {
	node.mu.Lock()
	defer node.mu.Unlock()
	return maps.Clone(node.members)
}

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
	if node.changingMembers || node.membershipIndex > node.commitIndex {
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
	index, err := node.appendMembership(members)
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

func (node *Node) RemoveMember(id int) error {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.role != leader || node.transferringTo != nobody {
		return ErrNotLeader
	}
	if node.changingMembers || node.membershipIndex > node.commitIndex {
		return ErrMembershipChangeActive
	}
	address, isMember := node.members[id]
	if !isMember {
		return fmt.Errorf("raft: node %d is not a member of this cluster", id)
	}
	if id == node.id {
		return ErrRemovingLeader
	}
	node.changingMembers = true
	defer func() { node.changingMembers = false }()

	node.learners[id] = address
	defer func() {
		delete(node.learners, id)
		delete(node.nextIndex, id)
		delete(node.matchIndex, id)
		node.syncTransportPeers()
	}()

	term := node.currentTerm
	members := maps.Clone(node.members)
	delete(members, id)
	index, err := node.appendMembership(members)
	if err != nil {
		return err
	}
	if err := node.replicateAndCommit(); err != nil {
		return err
	}
	if node.role != leader || node.currentTerm != term {
		return ErrNotLeader
	}
	if node.commitIndex < index {
		return ErrNotConfirmedByMajority
	}
	return nil
}

const maxCatchUpRounds = 10

func (node *Node) catchUp(peerID int, term uint64) error {
	for range maxCatchUpRounds {
		target := node.lastIndex()
		for node.matchIndex[peerID] < target {
			before := node.matchIndex[peerID]
			node.replicateTo(peerID)
			if node.role != leader || node.currentTerm != term {
				return ErrNotLeader
			}
			if node.matchIndex[peerID] == before {
				return fmt.Errorf("raft: node %d stopped responding while catching up", peerID)
			}
		}
		missing := node.log[node.matchIndex[peerID]:]
		if batchLength(missing) == len(missing) {
			return nil
		}
	}
	return ErrCannotKeepUp
}

func (node *Node) appendMembership(members map[int]string) (uint64, error) {
	value, err := encodeMembers(members)
	if err != nil {
		return 0, err
	}
	entry := wal.Entry{Index: node.lastIndex() + 1, Term: node.currentTerm, Type: wal.EntryMembership, Value: value}
	if err := node.logStore.Append(entry); err != nil {
		return 0, fmt.Errorf("raft: store membership entry %d: %w", entry.Index, err)
	}
	node.log = append(node.log, entry)
	return entry.Index, node.reloadMembers()
}

func (node *Node) saveCommittedMembers(entry wal.Entry) error {
	if entry.Index <= node.committedMembersIndex {
		return nil
	}
	members, err := decodeMembers(entry.Value)
	if err != nil {
		return fmt.Errorf("raft: membership entry %d: %w", entry.Index, err)
	}
	state := node.state()
	state.Members, state.MembersIndex = members, entry.Index
	return node.saveState(state)
}

func (node *Node) HandleJoin(req JoinRequest) (JoinResponse, error) {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.lastIndex() != 0 {
		return JoinResponse{}, fmt.Errorf("%w (it has %d log entries)", ErrNotEmpty, node.lastIndex())
	}
	if err := node.saveState(State{VotedFor: nobody}); err != nil {
		return JoinResponse{}, fmt.Errorf("raft: reset state: %w", err)
	}
	node.role = follower
	node.leaderID = nobody
	node.joining = true
	node.resetElectionTimer()
	return JoinResponse{NodeID: node.id}, node.reloadMembers()
}

func (node *Node) reloadMembers() error {
	switch {
	case len(node.committedMembers) > 0:
		node.members = node.committedMembers
	case node.joining:
		node.members = map[int]string{}
	default:
		node.members = map[int]string{node.id: node.address}
	}
	node.membershipIndex = node.committedMembersIndex
	for _, entry := range slices.Backward(node.log) {
		if entry.Index <= node.committedMembersIndex {
			break
		}
		if entry.Type != wal.EntryMembership {
			continue
		}
		members, err := decodeMembers(entry.Value)
		if err != nil {
			return fmt.Errorf("raft: membership entry %d: %w", entry.Index, err)
		}
		node.members = members
		node.membershipIndex = entry.Index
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

func (node *Node) isReplicationTarget(id int) bool {
	_, isMember := node.members[id]
	_, isLearner := node.learners[id]
	return id != node.id && (isMember || isLearner)
}

func (node *Node) replicationTargets() []int {
	targets := node.peers()
	for id := range node.learners {
		targets = append(targets, id)
	}
	return targets
}

func encodeMembers(members map[int]string) ([]byte, error) {
	return json.Marshal(membersToList(members))
}

func decodeMembers(value []byte) (map[int]string, error) {
	var list []member
	if err := json.Unmarshal(value, &list); err != nil {
		return nil, err
	}
	return membersFromList(list), nil
}

func membersToList(members map[int]string) []member {
	list := make([]member, 0, len(members))
	for _, id := range slices.Sorted(maps.Keys(members)) {
		list = append(list, member{ID: id, Address: members[id]})
	}
	return list
}

func membersFromList(list []member) map[int]string {
	members := make(map[int]string, len(list))
	for _, m := range list {
		members[m.ID] = m.Address
	}
	return members
}
