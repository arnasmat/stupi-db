package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/arnasmat/stupi-db/query"
	"github.com/arnasmat/stupi-db/server/kvpb"
)

type blockedWriteClient struct {
	kvpb.KVClient
	started chan struct{}
	release chan struct{}
}

func (remote *blockedWriteClient) Execute(ctx context.Context, req *kvpb.ExecuteRequest, _ ...grpc.CallOption) (*kvpb.ExecuteResponse, error) {
	if strings.HasPrefix(req.Line, "PUT ") {
		remote.started <- struct{}{}
		select {
		case <-remote.release:
			return &kvpb.ExecuteResponse{Output: "OK"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return &kvpb.ExecuteResponse{Output: "value"}, nil
}

func TestNoWriteResponseDoesNotLimitPendingWrites(t *testing.T) {
	const writes = 128
	remote := &blockedWriteClient{started: make(chan struct{}, writes), release: make(chan struct{})}
	client := &client{kv: remote}
	client.commands = query.NewClientEngine(&client.noWriteResponse)
	defer func() {
		close(remote.release)
		_ = client.waitWrites()
	}()
	if _, err := client.Execute("CONFSET NO_WRITE_RESPONSE true"); err != nil {
		t.Fatal(err)
	}

	writeReturned := make(chan error, 1)
	go func() {
		for i := 0; i < writes; i++ {
			if _, err := client.Execute("PUT key value"); err != nil {
				writeReturned <- err
				return
			}
		}
		writeReturned <- nil
	}()
	select {
	case err := <-writeReturned:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("input blocked waiting for write response")
	}
	for i := 0; i < writes; i++ {
		select {
		case <-remote.started:
		case <-time.After(time.Second):
			t.Fatal("write was not sent")
		}
	}

	readReturned := make(chan error, 1)
	go func() {
		output, err := client.Execute("GET key")
		if err == nil && output != "value" {
			err = fmt.Errorf("GET = %q, want value", output)
		}
		readReturned <- err
	}()
	select {
	case err := <-readReturned:
		t.Fatalf("read did not wait for outstanding write: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	for i := 0; i < writes; i++ {
		remote.release <- struct{}{}
	}
	select {
	case err := <-readReturned:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("read did not resume after write completed")
	}
}

func TestPipelinedWritesDrainBeforeReadsAndModeChanges(t *testing.T) {
	node := startNode(t)
	waitForLeader(t, node)
	output := runLines(t, node.Address(),
		"CONFSET NO_WRITE_RESPONSE true",
		"PUT first 1", "PUT second 2", "GET first",
		"DEL second", "GET second", "CONFGET NO_WRITE_RESPONSE",
		"CONFSET NO_WRITE_RESPONSE false", "PUT third 3", "CONFGET NO_WRITE_RESPONSE", "CONFGET PAGESIZE",
	)
	for _, want := range []string{`"1"`, "NOT FOUND", "true", "false", "8192"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "error:") || strings.Count(output, "OK") != 1 {
		t.Fatalf("unexpected write responses:\n%s", output)
	}
	if output := runLines(t, node.Address(), "CONFGET NO_WRITE_RESPONSE"); !strings.Contains(output, "false") {
		t.Fatalf("mode leaked into another session: %s", output)
	}
}

func TestPipelinedWritesDrainAtEOF(t *testing.T) {
	const writes = 128
	node := startNode(t)
	waitForLeader(t, node)
	lines := []string{"CONFSET NO_WRITE_RESPONSE true"}
	for i := 0; i < writes; i++ {
		lines = append(lines, fmt.Sprintf("PUT key%d value", i))
	}
	runLines(t, node.Address(), lines...)
	client, err := connect(node.Address())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	for i := 0; i < writes; i++ {
		if output, err := client.Execute(fmt.Sprintf("GET key%d", i)); err != nil || output != `"value"` {
			t.Fatalf("GET key%d after EOF = (%q, %v)", i, output, err)
		}
	}
}

func TestPipelinedWriteErrorsAreReportedAtExit(t *testing.T) {
	node := startNode(t)
	waitForLeader(t, node)
	var output bytes.Buffer
	input := "CONFSET NO_WRITE_RESPONSE true\n" + strings.Repeat("PUT\n", 16) + "exit\n"
	err := runCLI(strings.NewReader(input), &output, node.Address())
	if err == nil || strings.Count(err.Error(), "wrong number of arguments") != 16 {
		t.Fatalf("pending write error = %v", err)
	}
}
