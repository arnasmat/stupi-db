// VIBECODED TESTS BY AI, the only part of the codebase that wasnt properly made by us.

package raft

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestFileStateStoreRoundTrip(t *testing.T) {
	directory := t.TempDir()
	store := NewFileStateStore(filepath.Join(directory, "raft-state.json"))

	if state, err := store.Load(); err != nil || state.Term != 0 || state.VotedFor != nobody || state.MembersIndex != 0 {
		t.Fatalf("Load on missing file = (%+v, %v), want an empty state", state, err)
	}
	for _, want := range []State{
		{Term: 5, VotedFor: 2, Members: map[int]string{}},
		{Term: 6, VotedFor: nobody, Members: map[int]string{1: "a:1"}, MembersIndex: 3},
		{Term: 7, VotedFor: 3, Members: map[int]string{1: "a:1", 3: "c:3"}, MembersIndex: 9},
		{Term: 8, VotedFor: 1, Members: map[int]string{1: "a:1"}, Learners: map[int]string{4: "d:4"}, MembersIndex: 12},
	} {
		if err := store.Save(want); err != nil {
			t.Fatal(err)
		}
		got, err := NewFileStateStore(filepath.Join(directory, "raft-state.json")).Load()
		if err != nil || got.Term != want.Term || got.VotedFor != want.VotedFor || got.MembersIndex != want.MembersIndex || !maps.Equal(got.Members, want.Members) || !maps.Equal(got.Learners, want.Learners) {
			t.Fatalf("Load = (%+v, %v), want %+v", got, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(directory, "raft-state.json.tmp")); !os.IsNotExist(err) {
		t.Fatalf("temporary file left behind: %v", err)
	}
}

func TestFileStateStoreRejectsBadFiles(t *testing.T) {
	for name, content := range map[string]string{
		"not json":        "\x01\x02\x03",
		"unknown version": `{"Version": 99, "Term": 1}`,
		"no version":      `{"Term": 1}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "raft-state.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := NewFileStateStore(path).Load(); err == nil {
				t.Fatalf("Load accepted %q", content)
			}
		})
	}
}
