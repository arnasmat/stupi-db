package raft

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

type State struct {
	Term         uint64
	VotedFor     int
	Members      map[int]string
	Learners     map[int]string
	MembersIndex uint64
}

type StateStore interface {
	Load() (State, error)
	Save(state State) error
}

type FileStateStore struct {
	path string
}

const stateFileVersion = 1

type stateFile struct {
	Version      int
	Term         uint64
	VotedFor     int
	Members      []member
	MembersIndex uint64
}

func NewFileStateStore(path string) *FileStateStore {
	return &FileStateStore{path: path}
}

func (store *FileStateStore) Load() (State, error) {
	data, err := os.ReadFile(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, fmt.Errorf("raft: read state file: %w", err)
	}
	var file stateFile
	if err := json.Unmarshal(data, &file); err != nil {
		return State{}, fmt.Errorf("raft: state file %q: %w", store.path, err)
	}
	if file.Version != stateFileVersion {
		return State{}, fmt.Errorf("raft: state file %q has version %d, want %d", store.path, file.Version, stateFileVersion)
	}
	members, learners := membersFromList(file.Members)
	return State{
		Term:         file.Term,
		VotedFor:     file.VotedFor,
		Members:      members,
		Learners:     learners,
		MembersIndex: file.MembersIndex,
	}, nil
}

func (store *FileStateStore) Save(state State) error {
	data, err := json.MarshalIndent(stateFile{
		Version:      stateFileVersion,
		Term:         state.Term,
		VotedFor:     state.VotedFor,
		Members:      membersToList(state.Members, state.Learners),
		MembersIndex: state.MembersIndex,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("raft: encode state: %w", err)
	}

	tempPath := store.path + ".tmp"
	if err := writeAndSync(tempPath, data); err != nil {
		return fmt.Errorf("raft: write state file: %w", err)
	}
	if err := os.Rename(tempPath, store.path); err != nil {
		return fmt.Errorf("raft: replace state file: %w", err)
	}
	if err := syncDirectory(filepath.Dir(store.path)); err != nil {
		return fmt.Errorf("raft: sync state file directory: %w", err)
	}
	return nil
}

func writeAndSync(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(err, file.Close())
	}
	return file.Close()
}

func syncDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
