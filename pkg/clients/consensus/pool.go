package consensus

import (
	"context"
	"fmt"
	"sync"
	"time"

	v1 "github.com/ethpandaops/go-eth2-client/api/v1"
	v1all "github.com/ethpandaops/go-eth2-client/api/v1/all"
	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/gloas"
	"github.com/ethpandaops/go-eth2-client/spec/phase0"
	"github.com/sirupsen/logrus"
)

// stateRequestTimeout bounds each attempt to load the head state from a client.
// The validator and builder set caches hold their lock while loading, so a
// stalled client must not block their callers for the full http timeout.
const stateRequestTimeout = 60 * time.Second

type SchedulerMode uint8

var (
	RoundRobinScheduler SchedulerMode = 1
)

type PoolConfig struct {
	FollowDistance uint32 `yaml:"followDistance" envconfig:"CONSENSUS_POOL_FOLLOW_DISTANCE"`
	ForkDistance   uint32 `yaml:"forkDistance" envconfig:"CONSENSUS_POOL_FORK_DISTANCE"`
	SchedulerMode  string `yaml:"schedulerMode" envconfig:"CONSENSUS_POOL_SCHEDULER_MODE"`
}

type Pool struct {
	config         *PoolConfig
	ctx            context.Context
	logger         logrus.FieldLogger
	clientCounter  uint16
	clients        []*Client
	blockCache     *BlockCache
	forkCacheMutex sync.Mutex
	forkCache      map[int64][]*HeadFork

	schedulerMode  SchedulerMode
	schedulerMutex sync.Mutex
	rrLastIndexes  map[ClientType]uint16
}

func NewPool(ctx context.Context, config *PoolConfig, logger logrus.FieldLogger) (*Pool, error) {
	var err error

	pool := Pool{
		config:        config,
		ctx:           ctx,
		logger:        logger,
		clients:       make([]*Client, 0),
		forkCache:     map[int64][]*HeadFork{},
		rrLastIndexes: map[ClientType]uint16{},
	}

	switch config.SchedulerMode {
	case "", "rr", "roundrobin":
		pool.schedulerMode = RoundRobinScheduler
	default:
		return nil, fmt.Errorf("unknown pool schedulerMode: %v", config.SchedulerMode)
	}

	pool.blockCache, err = NewBlockCache(ctx, logger, config.FollowDistance)
	if err != nil {
		return nil, err
	}

	return &pool, nil
}

func (pool *Pool) GetBlockCache() *BlockCache {
	return pool.blockCache
}

func (pool *Pool) GetValidatorSet() map[phase0.ValidatorIndex]*v1all.Validator {
	return pool.blockCache.getCachedValidatorSet(func() map[phase0.ValidatorIndex]*v1all.Validator {
		clients := pool.getReadyEndpointsWithFallback()
		if len(clients) == 0 {
			pool.logger.Errorf("could not load validator set: no ready client")
			return nil
		}

		for _, client := range clients {
			ctx, cancel := context.WithTimeout(client.clientCtx, stateRequestTimeout)
			valset, err := client.GetRPCClient().GetStateValidators(ctx, "head")

			cancel()

			if err == nil {
				return valset
			}

			pool.logger.Warnf("could not load validator set from %v: %v", client.GetName(), err)
		}

		return nil
	})
}

func (pool *Pool) GetBuilderSet() []*BuilderInfo {
	return pool.blockCache.getCachedBuilderSet(func() []*BuilderInfo {
		clients := pool.getReadyEndpointsWithFallback()
		if len(clients) == 0 {
			pool.logger.Errorf("could not load builder set: no ready client")
			return nil
		}

		var state *all.BeaconState

		for _, client := range clients {
			var err error

			ctx, cancel := context.WithTimeout(client.clientCtx, stateRequestTimeout)
			state, err = client.GetRPCClient().GetState(ctx, "head")

			cancel()

			if err == nil {
				break
			}

			pool.logger.Warnf("could not load beacon state for builder set from %v: %v", client.GetName(), err)
		}

		if state == nil {
			return nil
		}

		if state.Version < spec.DataVersionGloas {
			return nil
		}

		// Update validator set cache from the same state
		pool.updateValidatorSetFromState(state)

		builders := make([]*BuilderInfo, len(state.Builders))
		for i, b := range state.Builders {
			builders[i] = &BuilderInfo{
				Index:   gloas.BuilderIndex(i),
				Builder: b,
			}
		}

		return builders
	})
}

func (pool *Pool) updateValidatorSetFromState(state *all.BeaconState) {
	if len(state.Validators) == 0 {
		return
	}

	specs := pool.blockCache.GetSpecs()
	if specs == nil {
		return
	}

	currentEpoch := phase0.Epoch(uint64(state.Slot) / specs.SlotsPerEpoch)

	valset := make(map[phase0.ValidatorIndex]*v1all.Validator, len(state.Validators))
	for i, val := range state.Validators {
		idx := phase0.ValidatorIndex(i)

		balance := phase0.Gwei(0)
		if i < len(state.Balances) {
			balance = state.Balances[i]
		}

		valset[idx] = &v1all.Validator{
			Index:     idx,
			Balance:   balance,
			Status:    computeValidatorStatus(val, currentEpoch),
			Validator: val,
		}
	}

	pool.blockCache.SetValidatorSet(valset)
}

func computeValidatorStatus(val *all.Validator, epoch phase0.Epoch) v1.ValidatorState {
	farFuture := phase0.Epoch(0xFFFFFFFFFFFFFFFF)

	if val.ActivationEligibilityEpoch == farFuture {
		return v1.ValidatorStatePendingInitialized
	}

	if val.ActivationEpoch > epoch {
		return v1.ValidatorStatePendingQueued
	}

	if val.ExitEpoch > epoch {
		if val.Slashed {
			return v1.ValidatorStateActiveSlashed
		}

		if val.ExitEpoch == farFuture {
			return v1.ValidatorStateActiveOngoing
		}

		return v1.ValidatorStateActiveExiting
	}

	if val.WithdrawableEpoch > epoch {
		if val.Slashed {
			return v1.ValidatorStateExitedSlashed
		}

		return v1.ValidatorStateExitedUnslashed
	}

	if val.EffectiveBalance != 0 {
		return v1.ValidatorStateWithdrawalPossible
	}

	return v1.ValidatorStateWithdrawalDone
}

func (pool *Pool) AddEndpoint(endpoint *ClientConfig) (*Client, error) {
	clientIdx := pool.clientCounter
	pool.clientCounter++

	client, err := pool.newPoolClient(clientIdx, endpoint)
	if err != nil {
		return nil, err
	}

	pool.clients = append(pool.clients, client)

	return client, nil
}

func (pool *Pool) GetAllEndpoints() []*Client {
	return pool.clients
}

func (pool *Pool) GetReadyEndpoint(clientType ClientType) *Client {
	canonicalFork := pool.GetCanonicalFork(-1)
	if canonicalFork == nil {
		return nil
	}

	readyClients := canonicalFork.ReadyClients
	if len(readyClients) == 0 {
		return nil
	}

	selectedClient := pool.runClientScheduler(readyClients, clientType)

	return selectedClient
}

// getReadyEndpointsWithFallback returns the ready clients of the canonical fork,
// starting with the one GetReadyEndpoint would pick. Callers that query the head
// state try the next client when one fails, because some clients (such as silver)
// only serve the finalized state.
func (pool *Pool) getReadyEndpointsWithFallback() []*Client {
	canonicalFork := pool.GetCanonicalFork(-1)
	if canonicalFork == nil || len(canonicalFork.ReadyClients) == 0 {
		return nil
	}

	selectedClient := pool.runClientScheduler(canonicalFork.ReadyClients, AnyClient)
	clients := []*Client{selectedClient}

	for _, client := range canonicalFork.ReadyClients {
		if client != selectedClient {
			clients = append(clients, client)
		}
	}

	return clients
}

func (pool *Pool) AwaitReadyEndpoint(ctx context.Context, clientType ClientType) *Client {
	for {
		client := pool.GetReadyEndpoint(clientType)
		if client != nil {
			return client
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(1 * time.Second):
		}
	}
}

func (pool *Pool) IsClientReady(client *Client) bool {
	if client == nil {
		return false
	}

	canonicalFork := pool.GetCanonicalFork(-1)
	if canonicalFork == nil {
		return false
	}

	readyClients := canonicalFork.ReadyClients
	for _, readyClient := range readyClients {
		if readyClient == client {
			return true
		}
	}

	return false
}

func (pool *Pool) runClientScheduler(readyClients []*Client, clientType ClientType) *Client {
	pool.schedulerMutex.Lock()
	defer pool.schedulerMutex.Unlock()

	if pool.schedulerMode == RoundRobinScheduler {
		var firstReadyClient *Client

		for _, client := range readyClients {
			if clientType != AnyClient && clientType != client.clientType {
				continue
			}

			if firstReadyClient == nil {
				firstReadyClient = client
			}

			if client.clientIdx > pool.rrLastIndexes[clientType] {
				pool.rrLastIndexes[clientType] = client.clientIdx
				return client
			}
		}

		if firstReadyClient == nil {
			return nil
		}

		pool.rrLastIndexes[clientType] = firstReadyClient.clientIdx

		return firstReadyClient
	}

	return readyClients[0]
}
