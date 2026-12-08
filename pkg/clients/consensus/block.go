package consensus

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/phase0"
)

type Block struct {
	Root         phase0.Root
	Slot         phase0.Slot
	headerMutex  sync.Mutex
	headerChan   chan bool
	header       *all.SignedBeaconBlockHeader
	blockMutex   sync.Mutex
	blockChan    chan bool
	block        *all.SignedBeaconBlock
	payloadMutex sync.Mutex
	payloadChan  chan bool
	payload      *all.SignedExecutionPayloadEnvelope
	seenMutex    sync.RWMutex
	seenMap      map[uint16]*Client
}

func (block *Block) GetSeenBy() []*Client {
	block.seenMutex.RLock()
	defer block.seenMutex.RUnlock()

	clients := make([]*Client, 0, len(block.seenMap))

	for _, client := range block.seenMap {
		clients = append(clients, client)
	}

	sort.Slice(clients, func(a, b int) bool {
		return clients[a].clientIdx < clients[b].clientIdx
	})

	return clients
}

func (block *Block) SetSeenBy(client *Client) {
	block.seenMutex.Lock()
	defer block.seenMutex.Unlock()

	block.seenMap[client.clientIdx] = client
}

func (block *Block) GetHeader() *all.SignedBeaconBlockHeader {
	return block.header
}

func (block *Block) AwaitHeader(ctx context.Context, timeout time.Duration) *all.SignedBeaconBlockHeader {
	if ctx == nil {
		ctx = context.Background()
	}

	select {
	case <-block.headerChan:
	case <-time.After(timeout):
	case <-ctx.Done():
	}

	return block.header
}

func (block *Block) GetBlock() *all.SignedBeaconBlock {
	return block.block
}

func (block *Block) AwaitBlock(ctx context.Context, timeout time.Duration) *all.SignedBeaconBlock {
	if ctx == nil {
		ctx = context.Background()
	}

	select {
	case <-block.blockChan:
	case <-time.After(timeout):
	case <-ctx.Done():
	}

	return block.block
}

func (block *Block) GetParentRoot() *phase0.Root {
	if block.header == nil {
		return nil
	}

	return &block.header.Message.ParentRoot
}

func (block *Block) SetHeader(header *all.SignedBeaconBlockHeader) {
	block.header = header
}

func (block *Block) EnsureHeader(loadHeader func() (*all.SignedBeaconBlockHeader, error)) error {
	if block.header != nil {
		return nil
	}

	block.headerMutex.Lock()
	defer block.headerMutex.Unlock()

	if block.header != nil {
		return nil
	}

	header, err := loadHeader()
	if err != nil {
		return err
	}

	if header == nil {
		return nil
	}

	block.header = header
	close(block.headerChan)

	return nil
}

func (block *Block) EnsureBlock(loadBlock func() (*all.SignedBeaconBlock, error)) (bool, error) {
	if block.block != nil {
		return false, nil
	}

	block.blockMutex.Lock()
	defer block.blockMutex.Unlock()

	if block.block != nil {
		return false, nil
	}

	blockBody, err := loadBlock()
	if err != nil {
		return false, err
	}

	if blockBody == nil {
		return false, nil
	}

	block.block = blockBody
	close(block.blockChan)

	return true, nil
}

// GetPayload returns the execution payload envelope if available.
func (block *Block) GetPayload() *all.SignedExecutionPayloadEnvelope {
	return block.payload
}

// AwaitPayload waits for the execution payload envelope to become available.
func (block *Block) AwaitPayload(ctx context.Context, timeout time.Duration) *all.SignedExecutionPayloadEnvelope {
	if ctx == nil {
		ctx = context.Background()
	}

	select {
	case <-block.payloadChan:
	case <-time.After(timeout):
	case <-ctx.Done():
	}

	return block.payload
}

// EnsurePayload loads and sets the execution payload envelope if not already set.
func (block *Block) EnsurePayload(loadPayload func() (*all.SignedExecutionPayloadEnvelope, error)) (bool, error) {
	if block.payload != nil {
		return false, nil
	}

	block.payloadMutex.Lock()
	defer block.payloadMutex.Unlock()

	if block.payload != nil {
		return false, nil
	}

	payload, err := loadPayload()
	if err != nil {
		return false, err
	}

	if payload == nil {
		return false, nil
	}

	block.payload = payload
	close(block.payloadChan)

	return true, nil
}
