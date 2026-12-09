package grpctransport

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/arnasmat/stupi-db/raft"
	"github.com/arnasmat/stupi-db/raft/raftpb"
	"github.com/arnasmat/stupi-db/wal"
)

const (
	requestTimeout    = 500 * time.Millisecond
	minBytesPerSecond = 1 << 20
	joinTimeout       = 2 * time.Second
	transferTimeout   = 2 * time.Second
)

type peer struct {
	address    string
	connection *grpc.ClientConn
	client     raftpb.RaftClient
}

type Client struct {
	mu    sync.Mutex
	peers map[int]peer
}

func NewClient() *Client {
	return &Client{peers: make(map[int]peer)}
}

func (client *Client) SetPeerAddresses(addresses map[int]string) {
	client.mu.Lock()
	defer client.mu.Unlock()

	for id, existing := range client.peers {
		if addresses[id] != existing.address {
			closeConnection(existing)
			delete(client.peers, id)
		}
	}
	for id, address := range addresses {
		if _, connected := client.peers[id]; connected {
			continue
		}
		connection, err := dial(address)
		if err != nil {
			log.Printf("grpctransport: node %d at %q: %v", id, address, err)
			continue
		}
		client.peers[id] = peer{address: address, connection: connection, client: raftpb.NewRaftClient(connection)}
	}
}

func (client *Client) Close() error {
	client.mu.Lock()
	defer client.mu.Unlock()
	var err error
	for id, peer := range client.peers {
		err = errors.Join(err, peer.connection.Close())
		delete(client.peers, id)
	}
	return err
}

func (client *Client) AppendEntries(peerID int, req raft.AppendEntriesRequest) (raft.AppendEntriesResponse, error) {
	peer, err := client.peer(peerID)
	if err != nil {
		return raft.AppendEntriesResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), appendEntriesTimeout(req.Entries))
	defer cancel()
	resp, err := peer.AppendEntries(ctx, appendEntriesRequestToProto(req))
	if err != nil {
		return raft.AppendEntriesResponse{}, unreachable(peerID, err)
	}
	return appendEntriesResponseFromProto(resp), nil
}

func (client *Client) RequestVote(peerID int, req raft.RequestVoteRequest) (raft.RequestVoteResponse, error) {
	peer, err := client.peer(peerID)
	if err != nil {
		return raft.RequestVoteResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	resp, err := peer.RequestVote(ctx, requestVoteRequestToProto(req))
	if err != nil {
		return raft.RequestVoteResponse{}, unreachable(peerID, err)
	}
	return requestVoteResponseFromProto(resp), nil
}

func (client *Client) TimeoutNow(peerID int, req raft.TimeoutNowRequest) error {
	peer, err := client.peer(peerID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), transferTimeout)
	defer cancel()
	if _, err := peer.TimeoutNow(ctx, timeoutNowRequestToProto(req)); err != nil {
		return unreachable(peerID, err)
	}
	return nil
}

func (client *Client) Join(address string, req raft.JoinRequest) (raft.JoinResponse, error) {
	connection, err := dial(address)
	if err != nil {
		return raft.JoinResponse{}, fmt.Errorf("%w: %s: %w", raft.ErrUnreachable, address, err)
	}
	defer closeConnection(peer{address: address, connection: connection})

	ctx, cancel := context.WithTimeout(context.Background(), joinTimeout)
	defer cancel()
	resp, err := raftpb.NewRaftClient(connection).Join(ctx, joinRequestToProto(req))
	if status.Code(err) == codes.FailedPrecondition {
		return raft.JoinResponse{}, errors.New(status.Convert(err).Message())
	}
	if err != nil {
		return raft.JoinResponse{}, fmt.Errorf("%w: %s: %w", raft.ErrUnreachable, address, err)
	}
	return joinResponseFromProto(resp), nil
}

func (client *Client) peer(peerID int) (raftpb.RaftClient, error) {
	client.mu.Lock()
	defer client.mu.Unlock()
	peer, ok := client.peers[peerID]
	if !ok {
		return nil, fmt.Errorf("%w: unknown node %d", raft.ErrUnreachable, peerID)
	}
	return peer.client, nil
}

func appendEntriesTimeout(entries []wal.Entry) time.Duration {
	size := 0
	for _, entry := range entries {
		size += len(entry.Key) + len(entry.Value)
	}
	return requestTimeout + time.Duration(size)*time.Second/minBytesPerSecond
}

func dial(address string) (*grpc.ClientConn, error) {
	return grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
}

func closeConnection(peer peer) {
	if err := peer.connection.Close(); err != nil {
		log.Printf("grpctransport: close connection to %q: %v", peer.address, err)
	}
}

func unreachable(peerID int, err error) error {
	return fmt.Errorf("%w: node %d: %w", raft.ErrUnreachable, peerID, err)
}
