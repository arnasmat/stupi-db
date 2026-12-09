package main

import (
	"context"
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

func TestWriteResponseDisabledDoesNotWait(t *testing.T) {
	t.Chdir(t.TempDir())
	const writes = 128
	remote := &blockedWriteClient{started: make(chan struct{}, writes), release: make(chan struct{})}
	client := &client{kv: remote}
	client.commands = query.NewEngine(nil)
	defer close(remote.release)
	if _, err := client.Execute("CONFSET NO_WRITE_RESPONSE true"); err != nil {
		t.Fatal(err)
	}

	returned := make(chan error, 1)
	go func() {
		for i := 0; i < writes; i++ {
			if _, err := client.Execute("PUT key value"); err != nil {
				returned <- err
				return
			}
		}
		returned <- nil
	}()
	select {
	case err := <-returned:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("input blocked waiting for write responses")
	}
	for i := 0; i < writes; i++ {
		select {
		case <-remote.started:
		case <-time.After(time.Second):
			t.Fatal("write was not sent")
		}
	}

	go func() {
		_, err := client.Execute("GET key")
		returned <- err
	}()
	select {
	case err := <-returned:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("read waited for outstanding writes")
	}
}

func TestWriteResponseCanBeEnabledAndDisabled(t *testing.T) {
	t.Chdir(t.TempDir())
	node := startNode(t)
	waitForLeader(t, node)
	client, err := connect(node.Address())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	if _, err := client.Execute("CONFSET NO_WRITE_RESPONSE true"); err != nil {
		t.Fatal(err)
	}
	if output, err := client.Execute("PUT async value"); err != nil || output != "" {
		t.Fatalf("async PUT = (%q, %v)", output, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		output, err := client.Execute("GET async")
		if err != nil {
			t.Fatal(err)
		}
		if output == `"value"` {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("async write did not reach node")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := client.Execute("CONFSET NO_WRITE_RESPONSE false"); err != nil {
		t.Fatal(err)
	}
	if output, err := client.Execute("PUT sync value"); err != nil || output != "OK" {
		t.Fatalf("sync PUT = (%q, %v)", output, err)
	}
}
