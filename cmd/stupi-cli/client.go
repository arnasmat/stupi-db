package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/arnasmat/stupi-db/config"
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
}

func connect(address string) (*client, error) {
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", address, err)
	}
	client := &client{address: address, connection: connection, kv: kvpb.NewKVClient(connection)}
	client.commands = query.NewEngine(nil)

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
	if client.commands.IsWrite(line) {
		noWriteResponse, err := config.NoWriteResponse()
		if err != nil {
			return "", err
		}
		if noWriteResponse {
			go client.execute(line)
			return "", nil
		}
	}

	output, handled, err := client.commands.ExecuteConfiguration(line)
	if handled {
		return output, err
	}
	return client.execute(line)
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
	return client.connection.Close()
}
