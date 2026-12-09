package raft

import (
	"cmp"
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
	ErrLeaderNotReady         = errors.New("raft: the leader has not committed an entry of its own term yet, try again in a moment")
)

type MembershipTransport interface {
	Transport
	Join(address string, req JoinRequest) (JoinResponse, error)
	SetPeerAddresses(addresses map[int]string)
}

type member struct {
	ID      int
	Address string
	Learner bool `json:",omitempty"`
}

func (node *Node) Members() map[int]string {
	node.mu.Lock()
	defer node.mu.Unlock()
	return maps.Clone(node.members)
}

func (node *Node) Learners() map[int]string {
	node.mu.Lock()
	defer node.mu.Unlock()
	return maps.Clone(node.learners)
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
	if !node.hasCommittedInCurrentTerm() {
		return 0, ErrLeaderNotReady
	}
	if node.changingMembers || node.membershipIndex > node.commitIndex {
		return 0, ErrMembershipChangeActive
	}
	if len(node.learners) > 0 {
		return 0, fmt.Errorf("%w: node %d is still catching up, wait until it is a member or remove it", ErrMembershipChangeActive, slices.Sorted(maps.Keys(node.learners))[0])
	}
	if id, known := node.idOf(address); known {
		return 0, fmt.Errorf("raft: %s is already node %d of this cluster", address, id)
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
	if _, known := node.addressOf(newID); known || newID == nobody {
		return 0, fmt.Errorf("raft: node id %d is already used in this cluster, delete the new node's data and restart it", newID)
	}

	learners := maps.Clone(node.learners)
	learners[newID] = address
	if err := node.changeMembership(term, node.members, learners); err != nil {
		return 0, err
	}
	return newID, nil
}

func (node *Node) RemoveMember(id int) error {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.role != leader || node.transferringTo != nobody {
		return ErrNotLeader
	}
	if !node.hasCommittedInCurrentTerm() {
		return ErrLeaderNotReady
	}
	if node.changingMembers || node.membershipIndex > node.commitIndex {
		return ErrMembershipChangeActive
	}
	address, known := node.addressOf(id)
	if !known {
		return fmt.Errorf("raft: node %d is not a member of this cluster", id)
	}
	if id == node.id {
		return ErrRemovingLeader
	}
	node.changingMembers = true
	defer func() { node.changingMembers = false }()

	node.leaving[id] = address
	defer func() {
		delete(node.leaving, id)
		delete(node.nextIndex, id)
		delete(node.matchIndex, id)
		node.syncTransportPeers()
	}()

	members, learners := maps.Clone(node.members), maps.Clone(node.learners)
	delete(members, id)
	delete(learners, id)
	return node.changeMembership(node.currentTerm, members, learners)
}

func (node *Node) changeMembership(term uint64, members, learners map[int]string) error {
	index, err := node.appendMembership(members, learners)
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
	node.sendToLearners()
	return nil
}

func (node *Node) promoteCaughtUpLearner() error {
	if node.role != leader || node.transferringTo != nobody || !node.hasCommittedInCurrentTerm() || node.changingMembers || node.membershipIndex > node.commitIndex {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(node.learners)) {
		if !node.isCaughtUp(id) {
			continue
		}
		members, learners := maps.Clone(node.members), maps.Clone(node.learners)
		members[id] = learners[id]
		delete(learners, id)
		if _, err := node.appendMembership(members, learners); err != nil {
			return err
		}
		return node.replicateAndCommit()
	}
	return nil
}

func (node *Node) hasCommittedInCurrentTerm() bool {
	if node.lastIndex() == 0 {
		return true
	}
	term, _ := node.termAt(node.commitIndex)
	return term == node.currentTerm
}

func (node *Node) isCaughtUp(id int) bool {
	match := node.matchIndex[id]
	if !node.responded[id] || match < node.membershipIndex {
		return false
	}
	missing := node.log[match:]
	return batchLength(missing) == len(missing)
}

func (node *Node) appendMembership(members, learners map[int]string) (uint64, error) {
	value, err := encodeMembers(members, learners)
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
	members, learners, err := decodeMembers(entry.Value)
	if err != nil {
		return fmt.Errorf("raft: membership entry %d: %w", entry.Index, err)
	}
	state := node.state()
	state.Members, state.Learners, state.MembersIndex = members, learners, entry.Index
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
	members, learners := node.committedMembers, node.committedLearners
	switch {
	case len(members) > 0:
	case node.joining:
		members = map[int]string{}
	default:
		members = map[int]string{node.id: node.address}
	}
	node.membershipIndex = node.committedMembersIndex
	for _, entry := range slices.Backward(node.log) {
		if entry.Index <= node.committedMembersIndex {
			break
		}
		if entry.Type != wal.EntryMembership {
			continue
		}
		var err error
		members, learners, err = decodeMembers(entry.Value)
		if err != nil {
			return fmt.Errorf("raft: membership entry %d: %w", entry.Index, err)
		}
		node.membershipIndex = entry.Index
		break
	}
	node.members, node.learners = members, learners
	if node.learners == nil {
		node.learners = map[int]string{}
	}
	for _, id := range node.replicationTargets() {
		if _, tracked := node.nextIndex[id]; !tracked {
			node.nextIndex[id] = node.lastIndex() + 1
			node.matchIndex[id] = 0
		}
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
		if address, _ := node.addressOf(id); address != "" {
			addresses[id] = address
		}
	}
	transport.SetPeerAddresses(addresses)
}

func (node *Node) addressOf(id int) (string, bool) {
	if address, ok := node.members[id]; ok {
		return address, true
	}
	if address, ok := node.learners[id]; ok {
		return address, true
	}
	address, ok := node.leaving[id]
	return address, ok
}

func (node *Node) idOf(address string) (int, bool) {
	for _, nodes := range []map[int]string{node.members, node.learners} {
		for id, nodeAddress := range nodes {
			if nodeAddress == address {
				return id, true
			}
		}
	}
	return 0, false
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
	_, known := node.addressOf(id)
	return id != node.id && known
}

func (node *Node) replicationTargets() []int {
	var targets []int
	for _, nodes := range []map[int]string{node.members, node.learners, node.leaving} {
		for _, id := range slices.Sorted(maps.Keys(nodes)) {
			if id != node.id && !slices.Contains(targets, id) {
				targets = append(targets, id)
			}
		}
	}
	return targets
}

func encodeMembers(members, learners map[int]string) ([]byte, error) {
	return json.Marshal(membersToList(members, learners))
}

func decodeMembers(value []byte) (members, learners map[int]string, err error) {
	var list []member
	if err := json.Unmarshal(value, &list); err != nil {
		return nil, nil, err
	}
	members, learners = membersFromList(list)
	return members, learners, nil
}

func membersToList(members, learners map[int]string) []member {
	list := make([]member, 0, len(members)+len(learners))
	for id, address := range members {
		list = append(list, member{ID: id, Address: address})
	}
	for id, address := range learners {
		list = append(list, member{ID: id, Address: address, Learner: true})
	}
	slices.SortFunc(list, func(a, b member) int { return cmp.Compare(a.ID, b.ID) })
	return list
}

func membersFromList(list []member) (members, learners map[int]string) {
	members, learners = make(map[int]string), make(map[int]string)
	for _, m := range list {
		if m.Learner {
			learners[m.ID] = m.Address
		} else {
			members[m.ID] = m.Address
		}
	}
	return members, learners
}
