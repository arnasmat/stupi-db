// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package main

import (
	"bytes"
	"slices"
	"testing"

	"github.com/arnasmat/stupi-db/db"
)

func TestPeerIDs(t *testing.T) {
	tests := []struct {
		id, count int
		want      []int
	}{
		{id: 1, count: 3, want: []int{2, 3}},
		{id: 2, count: 3, want: []int{1, 3}},
		{id: 3, count: 3, want: []int{1, 2}},
		{id: 4, count: 5, want: []int{1, 2, 3, 5}},
		{id: 1, count: 1, want: []int{}},
	}
	for _, tt := range tests {
		if got := peerIDs(tt.id, tt.count); !slices.Equal(got, tt.want) {
			t.Errorf("peerIDs(%d, %d) = %v, want %v", tt.id, tt.count, got, tt.want)
		}
	}
}

func TestStartReplicasWorksForAnyClusterSize(t *testing.T) {
	const size = 5
	databases := make([]*db.DB, 0, size)
	for range size {
		database, err := db.Create(t.TempDir(), 8192)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close() })
		databases = append(databases, database)
	}

	leader := startReplicas(databases)
	if err := leader.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := leader.Put([]byte("b"), []byte("2")); err != nil {
		t.Fatal(err)
	}

	for index, database := range databases {
		value, found, err := database.Get([]byte("a"))
		if err != nil || !found || !bytes.Equal(value, []byte("1")) {
			t.Errorf("node %d Get(a) = (%q, %v, %v), want \"1\"", index+1, value, found, err)
		}
	}
}
