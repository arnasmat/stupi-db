package raft

import "github.com/arnasmat/stupi-db/wal"

type Node struct {
	id          int
	role        role
	currentTerm uint64
	log         []wal.Entry
	commitIndex uint64
	peers       []*Node
}

type role int

const (
	follower role = iota
	candidate
	leader
)

func NewNode(id int) *Node {
	return &Node{id: id, role: follower}
}
