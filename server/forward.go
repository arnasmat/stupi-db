package server

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/arnasmat/stupi-db/server/kvpb"
)

type forwarder struct {
	mu          sync.Mutex
	connections map[string]*grpc.ClientConn
}

func newForwarder() *forwarder {
	return &forwarder{connections: make(map[string]*grpc.ClientConn)}
}

func (forwarder *forwarder) execute(ctx context.Context, leaderAddress, line string) (*kvpb.ExecuteResponse, error) {
	connection, err := forwarder.connection(leaderAddress)
	if err != nil {
		return nil, err
	}
	resp, err := kvpb.NewKVClient(connection).Execute(ctx, &kvpb.ExecuteRequest{Line: line, Forwarded: true})
	if err != nil {
		return nil, fmt.Errorf("leader %s did not answer: %s", leaderAddress, status.Convert(err).Message())
	}
	return resp, nil
}

func (forwarder *forwarder) pageSize(ctx context.Context, address string) (uint32, error) {
	connection, err := forwarder.connection(address)
	if err != nil {
		return 0, err
	}
	resp, err := kvpb.NewKVClient(connection).PageSize(ctx, &kvpb.PageSizeRequest{})
	if err != nil {
		return 0, fmt.Errorf("%s did not answer: %s", address, status.Convert(err).Message())
	}
	return resp.GetPageSize(), nil
}

func (forwarder *forwarder) connection(address string) (*grpc.ClientConn, error) {
	forwarder.mu.Lock()
	defer forwarder.mu.Unlock()
	if connection, ok := forwarder.connections[address]; ok {
		return connection, nil
	}
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", address, err)
	}
	forwarder.connections[address] = connection
	return connection, nil
}

func (forwarder *forwarder) Close() error {
	forwarder.mu.Lock()
	defer forwarder.mu.Unlock()
	var err error
	for _, connection := range forwarder.connections {
		err = errors.Join(err, connection.Close())
	}
	clear(forwarder.connections)
	return err
}
