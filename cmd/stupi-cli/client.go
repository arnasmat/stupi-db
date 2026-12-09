package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/arnasmat/stupi-db/query"
	"github.com/arnasmat/stupi-db/server/kvpb"
)

const (
	connectTimeout = 2 * time.Second
	commandTimeout = time.Minute
)

type client struct {
	address    string
	connection *grpc.ClientConn
	kv         kvpb.KVClient
	commands   *query.Engine

	noWriteResponse bool
	pendingWrites   sync.WaitGroup
	writeErrors     sync.Mutex
	writeError      error
}

func connect(address string) (*client, error) {
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", address, err)
	}
	client := &client{address: address, connection: connection, kv: kvpb.NewKVClient(connection)}
	client.commands = query.NewClientEngine(&client.noWriteResponse)

	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	if _, err := client.kv.Execute(ctx, &kvpb.ExecuteRequest{}); err != nil {
		return nil, errors.Join(
			fmt.Errorf("cannot connect to %s, is stupi-node running there? (%s)", address, status.Convert(err).Message()),
			client.Close(),
		)
	}
	return client, nil
}

func (client *client) Execute(line string) (string, error) {
	if client.noWriteResponse && client.commands.IsWrite(line) {
		client.pendingWrites.Add(1)
		go func() {
			defer client.pendingWrites.Done()
			if _, err := client.execute(line); err != nil {
				client.writeErrors.Lock()
				client.writeError = errors.Join(client.writeError, err)
				client.writeErrors.Unlock()
			}
		}()
		return "", nil
	}

	pendingError := client.waitWrites()
	output, handled, err := client.commands.ExecuteConfiguration(line)
	if handled {
		return output, errors.Join(pendingError, err)
	}
	output, err = client.execute(line)
	return output, errors.Join(pendingError, err)
}

func (client *client) waitWrites() error {
	client.pendingWrites.Wait()
	err := client.writeError
	client.writeError = nil
	return err
}

func (client *client) execute(line string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	resp, err := client.kv.Execute(ctx, &kvpb.ExecuteRequest{Line: line})
	if err != nil {
		return "", fmt.Errorf("%s did not answer: %s", client.address, status.Convert(err).Message())
	}
	if resp.GetError() != "" {
		return "", errors.New(resp.GetError())
	}
	return resp.GetOutput(), nil
}

func (client *client) Prompt() string {
	return client.address + "> "
}

func (client *client) Close() error {
	return errors.Join(client.waitWrites(), client.connection.Close())
}
