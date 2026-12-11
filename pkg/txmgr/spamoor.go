package txmgr

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethpandaops/assertoor/pkg/clients/execution"
	"github.com/ethpandaops/spamoor/spamoor"
	"github.com/ethpandaops/spamoor/txtypes"
	"github.com/holiman/uint256"
	"github.com/sirupsen/logrus"
)

type Spamoor struct {
	executionPool *execution.Pool
	clientPool    *spamoor.ClientPool
	txpool        *spamoor.TxPool
	clients       map[*execution.Client]*spamoor.Client
	clientIdx     atomic.Uint64
}

func NewSpamoor(ctx context.Context, logger logrus.FieldLogger, executionPool *execution.Pool) (*Spamoor, error) {
	s := &Spamoor{
		executionPool: executionPool,
		clients:       make(map[*execution.Client]*spamoor.Client),
	}

	clientPool := spamoor.NewClientPool(ctx, logger.WithField("module", "clientpool"))

	endpoints := executionPool.GetAllEndpoints()
	clientOptions := make([]*spamoor.ClientOptions, 0, len(endpoints))

	for _, client := range endpoints {
		clientOptions = append(clientOptions, s.getClientOptions(client))
	}

	err := clientPool.InitClients(clientOptions)
	if err != nil {
		return nil, err
	}

	// InitClients skips options it could not turn into a client, so a short
	// list would silently pair every later endpoint with another endpoint's
	// client — wiring transactions to the wrong node and checking the wrong
	// endpoint's groups. A client only fails to build on a malformed rpchost,
	// which is a config error worth stopping for.
	spamoorClients := clientPool.GetAllClients()
	if len(spamoorClients) != len(endpoints) {
		return nil, fmt.Errorf("spamoor initialized %d of %d execution endpoints; "+
			"check the endpoint configuration (executionGroups, headers)",
			len(spamoorClients), len(endpoints))
	}

	for i, client := range spamoorClients {
		if groupErr := verifyClientGroups(endpoints[i].GetEndpointConfig(), client); groupErr != nil {
			return nil, groupErr
		}

		s.clients[endpoints[i]] = client
	}

	txpool := spamoor.NewTxPool(&spamoor.TxPoolOptions{
		Context:    ctx,
		Logger:     logger.WithField("module", "txpool"),
		ClientPool: clientPool,
		ChainId:    clientPool.GetChainId(),

		ExternalBlockSource: &spamoor.ExternalBlockSource{
			SubscribeBlocks: func(ctx context.Context, capacity int) chan *spamoor.ExternalBlockEvent {
				blockSubscription := executionPool.GetBlockCache().SubscribeBlockEvent(10)
				blockEventChan := make(chan *spamoor.ExternalBlockEvent, capacity)

				go s.forwardBlocks(ctx, blockSubscription, blockEventChan)

				return blockEventChan
			},
		},
	})

	err = clientPool.PrepareClients()
	if err != nil {
		return nil, err
	}

	// Load chain state (gas limit, base fee, Amsterdam activation) once the
	// client pool is healthy so subsequent task submissions observe real
	// values instead of uninitialized defaults.
	initStatsCtx, cancelInitStats := context.WithTimeout(ctx, 30*time.Second)
	err = txpool.InitializeBlockStats(initStatsCtx)

	cancelInitStats()

	if err != nil {
		return nil, fmt.Errorf("failed to initialize block stats: %w", err)
	}

	s.clientPool = clientPool
	s.txpool = txpool

	return s, nil
}

func (s *Spamoor) getClientOptions(client *execution.Client) *spamoor.ClientOptions {
	rpcURL := client.GetEndpointConfig().URL
	rpcURL = fmt.Sprintf("name(%s)%s", client.GetName(), rpcURL)

	if groups := normalizedGroups(client.GetEndpointConfig()); len(groups) > 0 {
		rpcURL = fmt.Sprintf("group(%s)%s", strings.Join(groups, ","), rpcURL)
	}

	if headers := client.GetEndpointConfig().Headers; len(headers) > 0 {
		headerParts := make([]string, 0, len(headers))
		for key, value := range headers {
			headerParts = append(headerParts, fmt.Sprintf("%s: %s", key, value))
		}

		rpcURL = fmt.Sprintf("headers(%s)%s", strings.Join(headerParts, "|"), rpcURL)
	}

	opts := &spamoor.ClientOptions{
		RpcHost: rpcURL,
		ExternalClient: &spamoor.ExternalClientOptions{
			GetBlockHeight: func(_ context.Context) (uint64, error) {
				blockNum, _ := client.GetLastHead()
				return blockNum, nil
			},
		},
	}

	return opts
}

func (s *Spamoor) forwardBlocks(ctx context.Context, blockSubscription *execution.Subscription[*execution.Block], blockEventChan chan *spamoor.ExternalBlockEvent) {
	for {
		select {
		case <-ctx.Done():
			return
		case block := <-blockSubscription.Channel():
			time.Sleep(1 * time.Second) // wait for block to be seen by all clients

			seenBy := block.GetSeenBy()

			spamoorClients := make([]*spamoor.Client, 0, len(seenBy))

			for _, client := range seenBy {
				spamoorClient := s.GetClient(client)
				if spamoorClient == nil {
					continue
				}

				spamoorClients = append(spamoorClients, spamoorClient)
			}

			select {
			case <-ctx.Done():
				return
			case blockEventChan <- &spamoor.ExternalBlockEvent{
				Number:  block.Number,
				Clients: spamoorClients,
				Block: &spamoor.BlockWithHash{
					Hash:  block.Hash,
					Block: convertBlock(block.Hash, block.AwaitBlock(ctx, 10*time.Second)),
				},
			}:
			}
		}
	}
}

// convertBlock converts a go-ethereum block into the block representation used by
// spamoor. It returns nil if the block is not available or contains a transaction
// that cannot be converted, in which case spamoor loads the block body on its own.
func convertBlock(hash common.Hash, block *types.Block) *txtypes.Block {
	if block == nil {
		return nil
	}

	header := block.Header()
	txs := block.Transactions()

	res := &txtypes.Block{
		Header: txtypes.Header{
			Hash:       hash,
			ParentHash: header.ParentHash,
			Number:     block.NumberU64(),
			Timestamp:  header.Time,
			GasLimit:   header.GasLimit,
			GasUsed:    header.GasUsed,
			BaseFee:    new(big.Int),
		},
		Transactions: make([]*txtypes.Transaction, 0, len(txs)),
	}

	if header.BaseFee != nil {
		res.BaseFee.Set(header.BaseFee)
	}

	if header.BlobGasUsed != nil {
		res.BlobGasUsed = *header.BlobGasUsed
	}

	if header.ExcessBlobGas != nil {
		res.ExcessBlobGas = *header.ExcessBlobGas
	}

	for _, tx := range txs {
		converted, err := txtypes.FromGethTx(tx)
		if err != nil {
			return nil
		}

		res.Transactions = append(res.Transactions, converted)
	}

	return res
}

func (s *Spamoor) GetClientPool() *spamoor.ClientPool {
	return s.clientPool
}

func (s *Spamoor) GetTxPool() *spamoor.TxPool {
	return s.txpool
}

func (s *Spamoor) GetReadyClient() *spamoor.Client {
	idx := s.clientIdx.Add(1)
	return s.clientPool.GetClient(spamoor.WithClientSelectionMode(spamoor.SelectClientByIndex, int(idx%1000000)))
}

func (s *Spamoor) GetClient(client *execution.Client) *spamoor.Client {
	return s.clients[client]
}

func (s *Spamoor) GetWalletByPrivkey(ctx context.Context, privkey *ecdsa.PrivateKey) (*spamoor.Wallet, error) {
	publicKey := privkey.Public()
	publicKeyECDSA, ok := publicKey.(*ecdsa.PublicKey)

	if !ok {
		return nil, errors.New("error casting public key to ECDSA")
	}

	address := crypto.PubkeyToAddress(*publicKeyECDSA)

	wallet := spamoor.NewWallet(privkey, address)
	wallet = s.txpool.RegisterWallet(wallet, ctx)

	client := s.GetReadyClient()

	err := wallet.UpdateWallet(ctx, client, false)
	if err != nil {
		return nil, err
	}

	return wallet, nil
}

func (s *Spamoor) GetWalletByAddress(ctx context.Context, address common.Address) (*spamoor.Wallet, error) {
	wallet := spamoor.NewWallet(nil, address)
	wallet = s.txpool.RegisterWallet(wallet, ctx)

	client := s.GetReadyClient()

	err := wallet.UpdateWallet(ctx, client, false)
	if err != nil {
		return nil, err
	}

	return wallet, nil
}

// WalletPoolConfig holds configuration for creating a wallet pool.
type WalletPoolConfig struct {
	WalletCount   uint64
	WalletSeed    string
	RefillAmount  *uint256.Int
	RefillBalance *uint256.Int
}

// GetWalletPoolByPrivkey creates a wallet pool with child wallets derived from the given private key.
// This method prepares the wallets immediately after creation.
func (s *Spamoor) GetWalletPoolByPrivkey(ctx context.Context, logger logrus.FieldLogger, privkey *ecdsa.PrivateKey, config *WalletPoolConfig) (*spamoor.WalletPool, error) {
	walletPool, err := s.NewWalletPoolByPrivkey(ctx, logger, privkey)
	if err != nil {
		return nil, err
	}

	walletPool.SetWalletCount(config.WalletCount)
	walletPool.SetWalletSeed(config.WalletSeed)

	if config.RefillAmount != nil {
		walletPool.SetRefillAmount(config.RefillAmount)
	}

	if config.RefillBalance != nil {
		walletPool.SetRefillBalance(config.RefillBalance)
	}

	err = walletPool.PrepareWallets()
	if err != nil {
		return nil, fmt.Errorf("cannot prepare wallets: %w", err)
	}

	return walletPool, nil
}

// NewWalletPoolByPrivkey creates a wallet pool without preparation.
// Use this when the wallet count and config will be set by a scenario.
// Call walletPool.PrepareWallets() after configuration is complete.
func (s *Spamoor) NewWalletPoolByPrivkey(ctx context.Context, logger logrus.FieldLogger, privkey *ecdsa.PrivateKey) (*spamoor.WalletPool, error) {
	privkeyHex := fmt.Sprintf("%x", crypto.FromECDSA(privkey))

	rootWallet, err := spamoor.InitRootWallet(ctx, privkeyHex, s.clientPool, s.txpool, logger)
	if err != nil {
		return nil, fmt.Errorf("cannot initialize root wallet: %w", err)
	}

	// Enable the bulk-funding batcher contract. Without this, processFundingRequests
	// falls back to one tx per recipient with sequential nonces (e.g. funding 100 child
	// wallets emits 100 sequential-nonce txs from the root wallet). Recent EL txpool
	// changes (e.g. Erigon's MaxNonceGap=64 zombie-eviction landed in release/3.4 via
	// PR #19449) treat such bursts as nonce-gapped zombies when they arrive out of
	// order on parallel HTTP connections and reject them with
	// "INTERNAL_ERROR: nonce gap too large", stalling the entire test. The batcher
	// path packs all recipients into a single contract call, so funding 100 wallets
	// uses 1-2 root-wallet nonces total. Matches the pattern used by spamoor's own
	// CLI (cmd/spamoor/main.go) and daemon (cmd/spamoor-daemon/main.go).
	rootWallet.InitTxBatcher(ctx, s.txpool)

	walletPool := spamoor.NewWalletPool(ctx, logger, rootWallet, s.clientPool, s.txpool)

	return walletPool, nil
}

// verifyClientGroups checks that spamoor applied the endpoint's configured
// client groups. Group membership decides which scenarios reach an endpoint,
// so a silently ignored entry would send transactions somewhere the operator
// deliberately excluded. A "-name" entry (removing a group, e.g. "-default"
// to keep an endpoint out of the group-less selections) needs a spamoor
// version that supports removal; older versions treat it as a literal group
// name, which this check turns into a startup error instead of a surprise.
func verifyClientGroups(config *execution.ClientConfig, client *spamoor.Client) error {
	for _, group := range normalizedGroups(config) {
		if remove, found := strings.CutPrefix(group, "-"); found {
			if client.HasGroup(remove) {
				return fmt.Errorf(
					"endpoint %q: executionGroups asked to remove client group %q but the client is still in it "+
						"(the linked spamoor does not support group removal)",
					config.Name, remove)
			}

			continue
		}

		if !client.HasGroup(group) {
			return fmt.Errorf("endpoint %q: executionGroups requested client group %q but the client is not in it",
				config.Name, group)
		}
	}

	return nil
}

// normalizedGroups trims the endpoint's configured client groups and drops
// empty entries, matching what spamoor's own group(...) parser does. Without
// it a stray space makes the two disagree: spamoor applies the trimmed name
// while the check compares the raw one, which both fails startup spuriously
// on an added group and, worse, passes a removal that never took effect.
func normalizedGroups(config *execution.ClientConfig) []string {
	groups := make([]string, 0, len(config.Groups))

	for _, group := range config.Groups {
		if group = strings.TrimSpace(group); group != "" {
			groups = append(groups, group)
		}
	}

	return groups
}
