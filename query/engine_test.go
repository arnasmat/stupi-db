// VIBECODED TESTS BY AI

package query

import (
	"errors"
	"strings"
	"testing"
)

type fakeStorage struct {
	data map[string]string
	err  error
}

func newFakeStorage() *fakeStorage {
	return &fakeStorage{data: make(map[string]string)}
}

func (storage *fakeStorage) Get(key []byte) ([]byte, bool, error) {
	if storage.err != nil {
		return nil, false, storage.err
	}
	value, ok := storage.data[string(key)]
	if !ok {
		return nil, false, nil
	}
	return []byte(value), true, nil
}

func (storage *fakeStorage) Put(key, value []byte) error {
	if storage.err != nil {
		return storage.err
	}
	storage.data[string(key)] = string(value)
	return nil
}

func (storage *fakeStorage) Delete(key []byte) (bool, error) {
	if storage.err != nil {
		return false, storage.err
	}
	_, existed := storage.data[string(key)]
	delete(storage.data, string(key))
	return existed, nil
}

func TestEngineCommands(t *testing.T) {
	engine := NewEngine(newFakeStorage())

	steps := []struct {
		line string
		want string
	}{
		{"GET a", "NOT FOUND"},
		{"PUT a 1", "OK"},
		{"GET a", `"1"`},
		{"get a", `"1"`},
		{`PUT a "hello world"`, "OK"},
		{"GET a", `"hello world"`},
		{`PUT a "say \"hi\""`, "OK"},
		{"GET a", `"say \"hi\""`},
		{"DEL a", "DELETED"},
		{"DEL a", "NOT FOUND"},
		{"GET a", "NOT FOUND"},
		{"", ""},
		{"   ", ""},
	}

	for _, step := range steps {
		got, err := engine.Execute(step.line)
		if err != nil {
			t.Fatalf("Execute(%q) error: %v", step.line, err)
		}
		if got != step.want {
			t.Fatalf("Execute(%q) = %q, want %q", step.line, got, step.want)
		}
	}
}

func TestEngineErrors(t *testing.T) {
	tests := []struct {
		line    string
		wantErr error
	}{
		{"FOO a", ErrUnknownCommand},
		{"GET", ErrWrongArgsCount},
		{"GET a b", ErrWrongArgsCount},
		{"PUT a", ErrWrongArgsCount},
		{"DEL", ErrWrongArgsCount},
		{`GET "a`, ErrSyntax},
		{`"GET" a`, ErrSyntax},
		{"GET a;", ErrSyntax},
	}

	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			engine := NewEngine(newFakeStorage())
			_, err := engine.Execute(tt.line)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Execute(%q) error = %v, want %v", tt.line, err, tt.wantErr)
			}
		})
	}
}

func TestEngineWrapsStorageErrors(t *testing.T) {
	errBroken := errors.New("storage is broken")
	storage := newFakeStorage()
	storage.err = errBroken
	engine := NewEngine(storage)

	tests := []struct {
		line       string
		wantPrefix string
	}{
		{"GET a", "get: "},
		{"PUT a 1", "put: "},
		{"DEL a", "del: "},
	}

	for _, tt := range tests {
		_, err := engine.Execute(tt.line)
		if !errors.Is(err, errBroken) {
			t.Fatalf("Execute(%q) error = %v, want the storage error", tt.line, err)
		}
		if !strings.HasPrefix(err.Error(), tt.wantPrefix) {
			t.Fatalf("Execute(%q) error = %q, want prefix %q", tt.line, err, tt.wantPrefix)
		}
	}
}
