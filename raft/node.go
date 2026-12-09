package raft

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/arnasmat/stupi-db/wal"
)

var (
	ErrNotLeader              = errors.New("raft: not the leader")
	ErrNotConfirmedByMajority = errors.New("raft: write not confirmed by a majority, nodes unreachable or too slow; it could be applied if they catch up, or dropped if leadership changes first (safe to retry)")
)

type StateMachine interface {
	Apply(entry wal.Entry) (existed bool, err error)
}

type LogStore interface {
	Entries() ([]wal.Entry, error)
	Append(entries ...wal.Entry) error
	TruncateAfter(index uint64) error
}

type Node struct {
	mu sync.Mutex

	id          int
	role        role
	currentTerm uint64
	votedFor    int
	leaderID    int
	log         []wal.Entry
	commitIndex uint64
	lastApplied uint64

	ticksSinceHeard     int
	electionTimeout     int
	ticksSinceHeartbeat int

	waitingProposals map[uint64]*proposalResult
	transferringTo   int

	address         string
	members         map[int]string
	membershipIndex uint64
	learners        map[int]string
	leaving         map[int]string
	joining         bool
	changingMembers bool

	committedMembers      map[int]string
	committedLearners     map[int]string
	committedMembersIndex uint64

	transport    Transport
	stateMachine StateMachine
	logStore     LogStore
	stateStore   StateStore

	nextIndex  map[int]uint64
	matchIndex map[int]uint64
	responded  map[int]bool
	sendingTo  map[int]bool
	background sync.WaitGroup
}

type proposalResult struct {
	term    uint64
	applied bool
	existed bool
}

type role int

const (
	follower  role = 0
	candidate role = 1
	leader    role = 2
)

type Status struct {
	ID       int
	IsLeader bool
	Term     uint64
	LeaderID int
}

func NewNode(id int, address string, transport Transport, stateMachine StateMachine, logStore LogStore, stateStore StateStore, appliedIndex uint64) (*Node, error) {
	storedEntries, err := logStore.Entries()
	if err != nil {
		return nil, fmt.Errorf("raft: load log: %w", err)
	}
	stored, err := stateStore.Load()
	if err != nil {
		return nil, fmt.Errorf("raft: load state: %w", err)
	}
	node := &Node{
		id:           id,
		role:         follower,
		log:          storedEntries,
		address:      address,
		leaving:      make(map[int]string),
		transport:    transport,
		stateMachine: stateMachine,
		logStore:     logStore,
		stateStore:   stateStore,
		nextIndex:    make(map[int]uint64),
		matchIndex:   make(map[int]uint64),
		responded:    make(map[int]bool),
		sendingTo:    make(map[int]bool),

		committedMembers:      stored.Members,
		committedLearners:     stored.Learners,
		committedMembersIndex: stored.MembersIndex,

		waitingProposals: make(map[uint64]*proposalResult),
	}
	if err := node.reloadMembers(); err != nil {
		return nil, err
	}
	if appliedIndex > node.lastIndex() {
		return nil, fmt.Errorf("raft: applied index %d is beyond log end %d", appliedIndex, node.lastIndex())
	}
	node.lastApplied = appliedIndex
	node.commitIndex = appliedIndex
	lastLogTerm, _ := node.termAt(node.lastIndex())
	node.currentTerm = max(stored.Term, lastLogTerm)
	if stored.Term == node.currentTerm {
		node.votedFor = stored.VotedFor
	}
	node.resetElectionTimer()
	return node, nil
}

func (node *Node) becomeLeader() {
	node.role = leader
	node.leaderID = node.id
	node.ticksSinceHeartbeat = 0
	clear(node.responded)
	for _, id := range node.replicationTargets() {
		node.nextIndex[id] = node.lastIndex() + 1
		node.matchIndex[id] = 0
	}
}

func (node *Node) HandleAppendEntries(req AppendEntriesRequest) AppendEntriesResponse {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.isFromOutdatedLeader(req.Term) {
		return node.reply(false)
	}
	node.adoptNewerTerm(req.Term)
	if req.Term != node.currentTerm {
		return node.reply(false)
	}
	node.followLeader(req.LeaderID)

	if !node.hasEntry(req.PrevLogIndex, req.PrevLogTerm) {
		return node.reply(false)
	}

	if err := node.mergeEntries(req.Entries); err != nil {
		log.Printf("raft: node %d: %v", node.id, err)
		return node.reply(false)
	}
	node.followLeaderCommit(req.LeaderCommit, req.PrevLogIndex+uint64(len(req.Entries)))

	if err := node.applyCommitted(); err != nil {
		log.Printf("raft: node %d: %v (will retry on next message)", node.id, err)
	}
	return node.reply(true)
}

func (node *Node) isFromOutdatedLeader(term uint64) bool {
	return term < node.currentTerm
}

func (node *Node) adoptNewerTerm(term uint64) bool {
	if term <= node.currentTerm {
		return false
	}
	node.role = follower
	node.leaderID = nobody
	if err := node.saveTermAndVote(term, nobody); err != nil {
		log.Printf("raft: node %d: %v", node.id, err)
	}
	return true
}

func (node *Node) saveTermAndVote(term uint64, votedFor int) error {
	if term == node.currentTerm && votedFor == node.votedFor {
		return nil
	}
	state := node.state()
	state.Term, state.VotedFor = term, votedFor
	if err := node.saveState(state); err != nil {
		return fmt.Errorf("raft: save term %d: %w", term, err)
	}
	return nil
}

func (node *Node) state() State {
	return State{
		Term:         node.currentTerm,
		VotedFor:     node.votedFor,
		Members:      node.committedMembers,
		Learners:     node.committedLearners,
		MembersIndex: node.committedMembersIndex,
	}
}

func (node *Node) saveState(state State) error {
	if err := node.stateStore.Save(state); err != nil {
		return err
	}
	node.currentTerm, node.votedFor = state.Term, state.VotedFor
	node.committedMembers, node.committedLearners, node.committedMembersIndex = state.Members, state.Learners, state.MembersIndex
	return nil
}

func (node *Node) followLeader(leaderID int) {
	node.role = follower
	node.leaderID = leaderID
	node.resetElectionTimer()
}

func (node *Node) hasEntry(index, term uint64) bool {
	existingTerm, ok := node.termAt(index)
	return ok && existingTerm == term
}

func (node *Node) mergeEntries(entries []wal.Entry) error {
	for i, entry := range entries {
		if node.hasEntry(entry.Index, entry.Term) {
			continue
		}
		membershipChanged := false
		if entry.Index <= node.lastIndex() {
			if err := node.logStore.TruncateAfter(entry.Index - 1); err != nil {
				return fmt.Errorf("raft: truncate log after %d: %w", entry.Index-1, err)
			}
			node.log = node.log[:entry.Index-1]
			membershipChanged = true
		}
		newEntries := entries[i:]
		if err := node.logStore.Append(newEntries...); err != nil {
			return fmt.Errorf("raft: store entries %d-%d: %w", entry.Index, newEntries[len(newEntries)-1].Index, err)
		}
		node.log = append(node.log, newEntries...)
		for _, newEntry := range newEntries {
			membershipChanged = membershipChanged || newEntry.Type == wal.EntryMembership
		}
		if membershipChanged {
			return node.reloadMembers()
		}
		return nil
	}
	return nil
}

func (node *Node) followLeaderCommit(leaderCommit, lastNewIndex uint64) {
	node.commitIndex = max(node.commitIndex, min(leaderCommit, lastNewIndex))
}

func (node *Node) reply(success bool) AppendEntriesResponse {
	return AppendEntriesResponse{Term: node.currentTerm, Success: success, LastIndex: node.lastIndex()}
}

func (node *Node) Propose(entryType wal.EntryType, key, value []byte) (existed bool, err error) {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.role != leader || node.transferringTo != nobody {
		return false, ErrNotLeader
	}
	if node.lastIndex() == 0 && len(node.members) == 1 {
		if _, err := node.appendMembership(node.members, node.learners); err != nil {
			return false, err
		}
	}

	entry := wal.Entry{
		Index: node.lastIndex() + 1,
		Term:  node.currentTerm,
		Type:  entryType,
		Key:   bytes.Clone(key),
		Value: bytes.Clone(value),
	}
	if err := node.logStore.Append(entry); err != nil {
		return false, fmt.Errorf("raft: store entry %d: %w", entry.Index, err)
	}
	node.log = append(node.log, entry)

	result := &proposalResult{term: entry.Term}
	node.waitingProposals[entry.Index] = result
	defer delete(node.waitingProposals, entry.Index)

	if err := node.replicateAndCommit(); err != nil {
		return false, err
	}

	if result.applied {
		return result.existed, nil
	}
	if node.role != leader {
		return false, ErrNotLeader
	}
	if node.commitIndex < entry.Index {
		return false, ErrNotConfirmedByMajority
	}
	return false, fmt.Errorf("raft: entry %d committed but not applied yet", entry.Index)
}

func (node *Node) Heartbeat() error {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.role != leader {
		return nil
	}
	return node.heartbeat()
}

func (node *Node) heartbeat() error {
	if err := node.replicateAndCommit(); err != nil {
		return err
	}
	if err := node.promoteCaughtUpLearner(); err != nil {
		return err
	}
	node.sendToLearners()
	return nil
}

func (node *Node) Status() Status {
	node.mu.Lock()
	defer node.mu.Unlock()
	return Status{ID: node.id, IsLeader: node.role == leader, Term: node.currentTerm, LeaderID: node.leaderID}
}

func (node *Node) Run(ctx context.Context, ticks <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			if err := node.tick(); err != nil {
				log.Printf("raft: node %d: %v", node.id, err)
			}
		}
	}
}

func (node *Node) tick() error {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.role == leader {
		node.ticksSinceHeartbeat++
		if node.ticksSinceHeartbeat < heartbeatTicks {
			return nil
		}
		node.ticksSinceHeartbeat = 0
		return node.heartbeat()
	}
	node.ticksSinceHeard++
	if node.ticksSinceHeard < node.electionTimeout {
		return nil
	}
	return node.startPreVote()
}

func (node *Node) replicateAndCommit() error {
	for _, peerID := range node.replicationTargets() {
		if node.role != leader {
			break
		}
		if _, isLearner := node.learners[peerID]; isLearner {
			continue
		}
		node.replicateTo(peerID)
	}
	if node.role == leader {
		node.commitFromMajority()
	}
	return node.applyCommitted()
}

func (node *Node) replicateTo(peerID int) {
	term := node.currentTerm
	for node.isReplicationTarget(peerID) {
		req := node.requestFor(peerID)

		node.mu.Unlock()
		resp, err := node.transport.AppendEntries(peerID, req)
		node.mu.Lock()

		if err != nil {
			return
		}
		if node.adoptNewerTerm(resp.Term) || node.role != leader || node.currentTerm != term || !node.isReplicationTarget(peerID) {
			return
		}
		if resp.Success {
			node.responded[peerID] = true
			node.recordMatch(peerID, req.PrevLogIndex+uint64(len(req.Entries)))
			return
		}
		if !node.moveNextIndexBack(peerID, resp.LastIndex) {
			return
		}
	}
}

func (node *Node) sendToLearners() {
	if node.role != leader || node.membershipIndex > node.commitIndex {
		return
	}
	term := node.currentTerm
	for _, id := range slices.Sorted(maps.Keys(node.learners)) {
		if node.sendingTo[id] {
			continue
		}
		node.sendingTo[id] = true
		node.responded[id] = false
		node.background.Go(func() { node.sendInBackground(id, term) })
	}
}

func (node *Node) WaitForBackgroundSends() {
	node.background.Wait()
}

func (node *Node) sendInBackground(peerID int, term uint64) {
	node.mu.Lock()
	defer node.mu.Unlock()
	defer delete(node.sendingTo, peerID)
	for node.isLearnerOf(term, peerID) {
		before := node.matchIndex[peerID]
		node.replicateTo(peerID)
		if node.matchIndex[peerID] == before || node.matchIndex[peerID] >= node.lastIndex() {
			return
		}
	}
}

func (node *Node) isLearnerOf(term uint64, peerID int) bool {
	_, isLearner := node.learners[peerID]
	return isLearner && node.role == leader && node.currentTerm == term
}

func (node *Node) requestFor(peerID int) AppendEntriesRequest {
	prevIndex := node.nextIndex[peerID] - 1
	prevTerm, _ := node.termAt(prevIndex)
	return AppendEntriesRequest{
		Term:         node.currentTerm,
		LeaderID:     node.id,
		PrevLogIndex: prevIndex,
		PrevLogTerm:  prevTerm,
		Entries:      batch(node.log[prevIndex:]),
		LeaderCommit: node.commitIndex,
	}
}

const maxBatchBytes = 1 << 20

func batch(entries []wal.Entry) []wal.Entry {
	return slices.Clone(entries[:batchLength(entries)])
}

func batchLength(entries []wal.Entry) int {
	size := 0
	for i, entry := range entries {
		size += len(entry.Key) + len(entry.Value)
		if i > 0 && size > maxBatchBytes {
			return i
		}
	}
	return len(entries)
}

func (node *Node) recordMatch(peerID int, index uint64) {
	node.matchIndex[peerID] = max(node.matchIndex[peerID], index)
	node.nextIndex[peerID] = max(node.nextIndex[peerID], index+1)
}

func (node *Node) moveNextIndexBack(peerID int, peerLastIndex uint64) bool {
	next := node.nextIndex[peerID]
	lowest := node.matchIndex[peerID] + 1
	if next <= lowest {
		return false
	}
	node.nextIndex[peerID] = max(lowest, min(next-1, peerLastIndex+1))
	return true
}

func (node *Node) commitFromMajority() {
	for index := node.lastIndex(); index > node.commitIndex; index-- {
		if term, _ := node.termAt(index); term != node.currentTerm {
			return
		}
		if node.isOnMajority(index) {
			node.commitIndex = index
			return
		}
	}
}

func (node *Node) isOnMajority(index uint64) bool {
	count := 1
	for _, peerID := range node.peers() {
		if node.matchIndex[peerID] >= index {
			count++
		}
	}
	return node.isMajority(count)
}

func (node *Node) isMajority(count int) bool {
	return count > len(node.members)/2
}

func (node *Node) applyCommitted() error {
	for node.lastApplied < node.commitIndex {
		entry := node.log[node.lastApplied]
		if entry.Type == wal.EntryMembership {
			if err := node.saveCommittedMembers(entry); err != nil {
				return err
			}
		}
		existed, err := node.stateMachine.Apply(entry)
		if err != nil {
			return fmt.Errorf("raft: apply entry %d: %w", entry.Index, err)
		}
		if result, waiting := node.waitingProposals[entry.Index]; waiting && result.term == entry.Term {
			result.applied = true
			result.existed = existed
		}
		node.lastApplied++
	}
	return nil
}

func (node *Node) lastIndex() uint64 {
	if len(node.log) == 0 {
		return 0
	}
	return node.log[len(node.log)-1].Index
}

func (node *Node) termAt(index uint64) (uint64, bool) {
	if index == 0 {
		return 0, true
	}
	if index > node.lastIndex() {
		return 0, false
	}
	return node.log[index-1].Term, true
}
