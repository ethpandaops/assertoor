package generatedeposits

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	cryptorand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	ethcommon "github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethpandaops/assertoor/pkg/clients/consensus"
	"github.com/ethpandaops/assertoor/pkg/clients/execution"
	"github.com/ethpandaops/assertoor/pkg/types"
	v1 "github.com/ethpandaops/go-eth2-client/api/v1"
	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/spamoor/spamoor"
	"github.com/ethpandaops/spamoor/txbuilder"
	"github.com/ethpandaops/spamoor/txtypes"
	hbls "github.com/herumi/bls-eth-go-binary/bls"
	"github.com/holiman/uint256"
	"github.com/protolambda/zrnt/eth2/beacon/common"
	"github.com/protolambda/zrnt/eth2/util/hashing"
	"github.com/protolambda/ztyp/tree"
	"github.com/sirupsen/logrus"
	"github.com/tyler-smith/go-bip39"
	e2types "github.com/wealdtech/go-eth2-types/v2"
	util "github.com/wealdtech/go-eth2-util"

	depositcontract "github.com/ethpandaops/assertoor/pkg/tasks/generate_deposits/deposit_contract"
)

var (
	TaskName       = "generate_deposits"
	TaskDescriptor = &types.TaskDescriptor{
		Name:        TaskName,
		Description: "Generates deposits and sends them to the network",
		Category:    "validator",
		Config:      DefaultConfig(),
		Outputs: []types.TaskOutputDefinition{
			{
				Name:        "validatorPubkeys",
				Type:        "array",
				Description: "Array of validator public keys for the deposits.",
			},
			{
				Name:        "depositTransactions",
				Type:        "array",
				Description: "Array of deposit transaction hashes.",
			},
			{
				Name:        "depositReceipts",
				Type:        "array",
				Description: "Array of deposit transaction receipts.",
			},
			{
				Name:        "includedDeposits",
				Type:        "number",
				Description: "Number of deposits included on beacon chain (when awaitInclusion is enabled).",
			},
		},
		NewTask: NewTask,
	}
)

type Task struct {
	ctx                 *types.TaskContext
	options             *types.TaskOptions
	config              Config
	logger              logrus.FieldLogger
	valkeySeed          []byte
	nextIndex           uint64
	lastIndex           uint64
	walletPrivKey       *ecdsa.PrivateKey
	depositContractAddr ethcommon.Address
}

func NewTask(ctx *types.TaskContext, options *types.TaskOptions) (types.Task, error) {
	return &Task{
		ctx:     ctx,
		options: options,
		logger:  ctx.Logger.GetLogger(),
	}, nil
}

func (t *Task) Config() interface{} {
	return t.config
}

func (t *Task) Timeout() time.Duration {
	return t.options.Timeout.Duration
}

func (t *Task) LoadConfig() error {
	config := DefaultConfig()

	// parse static config
	if t.options.Config != nil {
		if err := t.options.Config.Unmarshal(&config); err != nil {
			return fmt.Errorf("error parsing task config for %v: %w", TaskName, err)
		}
	}

	// load dynamic vars
	err := t.ctx.Vars.ConsumeVars(&config, t.options.ConfigVars)
	if err != nil {
		return err
	}

	// validate config
	if valerr := config.Validate(); valerr != nil {
		return valerr
	}

	if config.Mnemonic != "" {
		t.valkeySeed, err = t.mnemonicToSeed(config.Mnemonic)
		if err != nil {
			return err
		}

		t.logger.Infof("validator key seed: 0x%x", t.valkeySeed)
	}

	t.walletPrivKey, err = crypto.HexToECDSA(config.WalletPrivkey)
	if err != nil {
		return err
	}

	t.config = config
	t.depositContractAddr = ethcommon.HexToAddress(config.DepositContract)

	return nil
}

//nolint:gocyclo // ignore
func (t *Task) Execute(ctx context.Context) error {
	if t.config.StartIndex > 0 {
		t.nextIndex = uint64(t.config.StartIndex)
	}

	if t.config.IndexCount > 0 {
		t.lastIndex = t.nextIndex + uint64(t.config.IndexCount)
	}

	var subscription *consensus.Subscription[*consensus.Block]
	if t.config.LimitPerSlot > 0 {
		subscription = t.ctx.Scheduler.GetServices().ClientPool().GetConsensusPool().GetBlockCache().SubscribeBlockEvent(10)
		defer subscription.Unsubscribe()
	}

	// Subscribe early so we don't miss the block containing the deposit.
	// With EIP-6110, deposits are included in the same beacon block as the EL transaction.
	var inclusionSubscription *consensus.Subscription[*consensus.Block]
	if t.config.AwaitInclusion {
		inclusionSubscription = t.ctx.Scheduler.GetServices().ClientPool().GetConsensusPool().GetBlockCache().SubscribeBlockEvent(10)
		defer inclusionSubscription.Unsubscribe()
	}

	var pendingChan chan bool

	pendingWg := sync.WaitGroup{}

	if t.config.LimitPending > 0 {
		pendingChan = make(chan bool, t.config.LimitPending)
	}

	perSlotCount := 0
	totalCount := 0

	// Calculate target count for progress reporting
	targetCount := 0
	if t.config.LimitTotal > 0 {
		targetCount = t.config.LimitTotal
	} else if t.lastIndex > 0 {
		targetCount = int(t.lastIndex - t.nextIndex) //nolint:gosec // G115: difference is bounded by config values
	}

	t.ctx.ReportProgress(0, "Starting deposit generation")

	depositTransactions := []string{}
	validatorPubkeys := []string{}
	depositReceipts := map[string]*txtypes.Receipt{}
	depositReceiptsMtx := sync.Mutex{}

	for {
		accountIdx := t.nextIndex
		t.nextIndex++

		if pendingChan != nil {
			select {
			case <-ctx.Done():
				return nil
			case pendingChan <- true:
			}
		}

		pendingWg.Add(1)

		pubkey, tx, err := t.generateDeposit(ctx, accountIdx, func(tx *txtypes.Transaction, receipt *txtypes.Receipt, err error) {
			if pendingChan != nil {
				<-pendingChan
			}

			depositReceiptsMtx.Lock()

			depositReceipts[tx.Hash().Hex()] = receipt

			depositReceiptsMtx.Unlock()

			switch {
			case receipt != nil:
				t.logger.Infof("deposit %v confirmed in block %v (nonce: %v, status: %v)", tx.Hash().Hex(), receipt.BlockNumber, tx.Nonce(), receipt.Status)
			case err != nil:
				t.logger.Errorf("error awaiting deposit transaction receipt: %v", err.Error())
			default:
				t.logger.Warnf("no receipt for deposit transaction: %v", tx.Hash().Hex())
			}

			pendingWg.Done()
		})
		if err != nil {
			t.logger.Errorf("error generating deposit: %v", err.Error())
			// Note: onComplete callback is still called by spamoor even on error,
			// so we don't call pendingWg.Done() here
		} else {
			perSlotCount++
			totalCount++

			validatorPubkeys = append(validatorPubkeys, pubkey.String())
			depositTransactions = append(depositTransactions, tx.Hash().Hex())

			// Report progress
			if targetCount > 0 {
				progress := float64(totalCount) / float64(targetCount) * 100
				t.ctx.ReportProgress(progress, fmt.Sprintf("Generated %d/%d deposits", totalCount, targetCount))
			} else {
				t.ctx.ReportProgress(0, fmt.Sprintf("Generated %d deposits", totalCount))
			}
		}

		if t.lastIndex > 0 && t.nextIndex >= t.lastIndex {
			break
		}

		if t.config.LimitTotal > 0 && totalCount >= t.config.LimitTotal {
			break
		}

		if t.config.LimitPerSlot > 0 && perSlotCount >= t.config.LimitPerSlot {
			// await next block
			perSlotCount = 0

			select {
			case <-ctx.Done():
				return nil
			case <-subscription.Channel():
			}
		} else if ctx.Err() != nil {
			return nil
		}
	}

	if t.config.AwaitReceipt {
		pendingWg.Wait()
	}

	if t.config.ValidatorPubkeysResultVar != "" {
		t.ctx.Vars.SetVar(t.config.ValidatorPubkeysResultVar, validatorPubkeys)
	}

	t.ctx.Outputs.SetVar("validatorPubkeys", validatorPubkeys)

	if t.config.DepositTransactionsResultVar != "" {
		t.ctx.Vars.SetVar(t.config.DepositTransactionsResultVar, depositTransactions)
	}

	t.ctx.Outputs.SetVar("depositTransactions", depositTransactions)

	receiptList := []interface{}{}

	for _, txhash := range depositTransactions {
		var receiptMap map[string]interface{}

		receipt := depositReceipts[txhash]
		if receipt == nil {
			receiptMap = nil
		} else {
			receiptJSON, err := json.Marshal(receipt)
			if err == nil {
				receiptMap = map[string]interface{}{}

				err = json.Unmarshal(receiptJSON, &receiptMap)
				if err != nil {
					t.logger.Errorf("could not unmarshal transaction receipt for result var: %v", err)

					receiptMap = nil
				}
			} else {
				t.logger.Errorf("could not marshal transaction receipt for result var: %v", err)
			}
		}

		receiptList = append(receiptList, receiptMap)
	}

	if t.config.DepositReceiptsResultVar != "" {
		t.ctx.Vars.SetVar(t.config.DepositReceiptsResultVar, receiptList)
	}

	t.ctx.Outputs.SetVar("depositReceipts", receiptList)

	t.ctx.ReportProgress(100, fmt.Sprintf("Completed generating %d deposits", totalCount))

	if t.config.FailOnReject {
		for _, txhash := range depositTransactions {
			if depositReceipts[txhash] == nil {
				t.logger.Errorf("no receipt for deposit transaction: %v", txhash)
				t.ctx.SetResult(types.TaskResultFailure)

				break
			}

			if depositReceipts[txhash].Status == 0 {
				t.logger.Errorf("deposit transaction failed: %v", txhash)
				t.ctx.SetResult(types.TaskResultFailure)

				break
			}
		}
	}

	// Await inclusion in beacon blocks if configured
	if t.config.AwaitInclusion && len(validatorPubkeys) > 0 {
		err := t.awaitInclusion(ctx, inclusionSubscription, validatorPubkeys, totalCount)
		if err != nil {
			return err
		}
	}

	return nil
}

func (t *Task) awaitInclusion(ctx context.Context, blockSubscription *consensus.Subscription[*consensus.Block], validatorPubkeys []string, totalCount int) error {
	// Create a map of pending pubkeys for faster lookup
	pendingPubkeys := make(map[string]bool, len(validatorPubkeys))
	for _, pubkey := range validatorPubkeys {
		pendingPubkeys[pubkey] = true
	}

	includedCount := 0
	t.ctx.Outputs.SetVar("includedDeposits", includedCount)

	t.logger.Infof("waiting for %d deposits to be included in beacon blocks", len(pendingPubkeys))
	t.ctx.ReportProgress(50, fmt.Sprintf("Awaiting inclusion: 0/%d deposits included", len(pendingPubkeys)))

	for len(pendingPubkeys) > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case block := <-blockSubscription.Channel():
			blockData := block.AwaitBlock(ctx, 2*time.Second)
			if blockData == nil {
				continue
			}

			// Check old-style deposits (pre-Electra)
			deposits, err := blockData.Deposits()
			if err == nil {
				for _, deposit := range deposits {
					pubkeyStr := deposit.Data.PublicKey.String()
					if pendingPubkeys[pubkeyStr] {
						delete(pendingPubkeys, pubkeyStr)

						includedCount++
					}
				}
			}

			// Check EIP-6110 deposit requests from execution requests
			if blockData.Version >= spec.DataVersionGloas {
				// GLOAS: execution requests are in the separate payload envelope
				payload := block.AwaitPayload(ctx, 2*time.Second)

				if payload != nil {
					payloadData := payload.Gloas
					if payloadData != nil && payloadData.Message.ExecutionRequests != nil {
						for _, depositReq := range payloadData.Message.ExecutionRequests.Deposits {
							pubkeyStr := depositReq.Pubkey.String()
							if pendingPubkeys[pubkeyStr] {
								delete(pendingPubkeys, pubkeyStr)

								includedCount++
							}
						}
					}
				}
			} else {
				// Electra: execution requests are in the beacon block body
				execRequests, err := blockData.ExecutionRequests()
				if err == nil && execRequests != nil {
					deposits, err := execRequests.Deposits()
					if err == nil {
						for _, depositReq := range deposits {
							pubkeyStr := depositReq.Pubkey.String()
							if pendingPubkeys[pubkeyStr] {
								delete(pendingPubkeys, pubkeyStr)

								includedCount++
							}
						}
					}
				}
			}

			t.ctx.Outputs.SetVar("includedDeposits", includedCount)

			if includedCount > 0 {
				inclusionProgress := float64(includedCount) / float64(totalCount) * 50
				t.ctx.ReportProgress(50+inclusionProgress,
					fmt.Sprintf("Awaiting inclusion: %d/%d deposits included", includedCount, totalCount))

				t.logger.Infof("deposits included in block %d (%d/%d)",
					block.Slot, includedCount, totalCount)
			}
		}
	}

	t.ctx.SetResult(types.TaskResultSuccess)
	t.ctx.ReportProgress(100, fmt.Sprintf("All %d deposits included on beacon chain", totalCount))

	return nil
}

func (t *Task) generateDeposit(ctx context.Context, accountIdx uint64, onComplete spamoor.TxCompleteFn) (*common.BLSPubkey, *txtypes.Transaction, error) {
	clientPool := t.ctx.Scheduler.GetServices().ClientPool()
	validatorSet := t.ctx.Scheduler.GetServices().ClientPool().GetConsensusPool().GetValidatorSet()

	var validatorPubkey []byte

	var validatorPrivkey *e2types.BLSPrivateKey

	if t.valkeySeed != nil {
		validatorKeyPath := fmt.Sprintf("m/12381/3600/%d/0/0", accountIdx)

		validatorPriv, err := util.PrivateKeyFromSeedAndPath(t.valkeySeed, validatorKeyPath)
		if err != nil {
			return nil, nil, fmt.Errorf("failed generating validator key %v: %w", validatorKeyPath, err)
		}

		validatorPrivkey = validatorPriv

		validatorPubkey = validatorPrivkey.PublicKey().Marshal()
		t.logger.Debugf("generated validator pubkey %v: 0x%x", validatorKeyPath, validatorPubkey)
	} else {
		validatorPubkey = ethcommon.FromHex(t.config.PublicKey)
	}

	var validator *v1.Validator

	for _, val := range validatorSet {
		if bytes.Equal(val.Validator.PublicKey[:], validatorPubkey) {
			validator = val
			break
		}
	}

	if t.valkeySeed != nil && validator != nil {
		t.logger.Warnf("validator already exists on chain (index: %v)", validator.Index)
	} else if t.valkeySeed == nil && validator == nil {
		t.logger.Warnf("validator not found on chain for topup deposit")
	}

	var pub common.BLSPubkey

	var withdrCreds []byte

	copy(pub[:], validatorPubkey)

	switch {
	case t.config.WithdrawalCredentials != "":
		withdrCreds = ethcommon.FromHex(t.config.WithdrawalCredentials)
	case t.config.TopUpDeposit:
		withdrCreds = ethcommon.FromHex("0x0000000000000000000000000000000000000000000000000000000000000000")
	default:
		withdrAccPath := fmt.Sprintf("m/12381/3600/%d/0", accountIdx)

		withdrPrivkey, err2 := util.PrivateKeyFromSeedAndPath(t.valkeySeed, withdrAccPath)
		if err2 != nil {
			return nil, nil, fmt.Errorf("failed generating key %v: %w", withdrAccPath, err2)
		}

		withdrPubKey := withdrPrivkey.PublicKey().Marshal()
		t.logger.Debugf("generated withdrawal pubkey %v: 0x%x", withdrAccPath, withdrPubKey)

		withdrKeyHash := hashing.Hash(withdrPubKey)
		withdrCreds = withdrKeyHash[:]
		withdrCreds[0] = common.BLS_WITHDRAWAL_PREFIX
	}

	// Convert deposit amount from ETH to Gwei using big.Int to avoid overflow
	depositAmountGwei := new(big.Int).SetUint64(t.config.DepositAmount)
	depositAmountGwei.Mul(depositAmountGwei, big.NewInt(1000000000))

	if !depositAmountGwei.IsUint64() {
		return nil, nil, fmt.Errorf("deposit amount too large: %v ETH", t.config.DepositAmount)
	}

	depositData := common.DepositData{
		Pubkey:                pub,
		WithdrawalCredentials: tree.Root(withdrCreds),
		Amount:                common.Gwei(depositAmountGwei.Uint64()),
		Signature:             common.BLSSignature{},
	}

	if err := t.signDepositData(&depositData, validatorPrivkey); err != nil {
		return nil, nil, err
	}

	dataRoot := depositData.HashTreeRoot(tree.GetHashFn())

	// generate deposit transaction

	var clients []*execution.Client

	if t.config.ClientPattern == "" && t.config.ExcludeClientPattern == "" {
		clients = clientPool.GetExecutionPool().AwaitReadyEndpoints(ctx, true)
		if len(clients) == 0 {
			return nil, nil, ctx.Err()
		}
	} else {
		poolClients := clientPool.GetClientsByNamePatterns(t.config.ClientPattern, t.config.ExcludeClientPattern)
		if len(poolClients) == 0 {
			return nil, nil, fmt.Errorf("no client found with pattern %v", t.config.ClientPattern)
		}

		clients = make([]*execution.Client, len(poolClients))
		for i, c := range poolClients {
			clients[i] = c.ExecutionClient
		}
	}

	depositContract, err := depositcontract.NewDepositContract(t.depositContractAddr, clients[0].GetRPCClient().GetEthClient())
	if err != nil {
		return nil, nil, fmt.Errorf("cannot create bound instance of DepositContract: %w", err)
	}

	walletMgr := t.ctx.Scheduler.GetServices().WalletManager()

	spamoorClients := make([]*spamoor.Client, len(clients))
	for i, c := range clients {
		spamoorClients[i] = walletMgr.GetClient(c)
	}

	txWallet, err := walletMgr.GetWalletByPrivkey(t.ctx.Scheduler.GetTestRunCtx(), t.walletPrivKey)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot initialize wallet: %w", err)
	}

	t.logger.Infof("wallet: %v [nonce: %v]  %v ETH", txWallet.GetAddress().Hex(), txWallet.GetNonce(), txWallet.GetReadableBalance(18, 0, 4, false, false))

	amount := big.NewInt(0).SetUint64(uint64(depositData.Amount))
	amount.Mul(amount, big.NewInt(1000000000))

	txMeta := &txbuilder.TxMetadata{
		GasFeeCap: uint256.MustFromBig(big.NewInt(t.config.DepositTxFeeCap)),
		GasTipCap: uint256.MustFromBig(big.NewInt(t.config.DepositTxTipCap)),
		Gas:       400000,
		Value:     uint256.MustFromBig(amount),
	}

	tx, err := txWallet.BuildBoundTx(ctx, txMeta, func(opts *bind.TransactOpts) (*ethtypes.Transaction, error) {
		return depositContract.Deposit(opts, depositData.Pubkey[:], depositData.WithdrawalCredentials[:], depositData.Signature[:], dataRoot)
	})
	if err != nil {
		return nil, nil, fmt.Errorf("cannot build deposit transaction: %w", err)
	}

	err = walletMgr.GetTxPool().SendTransaction(ctx, txWallet, tx, &spamoor.SendTransactionOptions{
		Client:      spamoorClients[0],
		ClientList:  spamoorClients,
		Rebroadcast: true,
		OnComplete:  onComplete,
		LogFn: func(client *spamoor.Client, retry int, rebroadcast int, err error) {
			if err != nil {
				return
			}

			logEntry := t.logger.WithFields(logrus.Fields{
				"client": client.GetName(),
			})

			if rebroadcast > 0 {
				logEntry = logEntry.WithField("rebroadcast", rebroadcast)
			}

			logEntry.Infof("submitted deposit transaction (account idx: %v, nonce: %v, attempt: %v)", accountIdx, tx.Nonce(), retry)
		},
	})
	if err != nil {
		txWallet.MarkSkippedNonce(tx.Nonce())
		return nil, nil, fmt.Errorf("failed sending deposit transaction: %w", err)
	}

	return &pub, tx, nil
}

func (t *Task) signDepositData(depositData *common.DepositData, validatorPrivkey *e2types.BLSPrivateKey) error {
	if t.config.TopUpDeposit {
		return nil
	}

	useInvalid, err := t.shouldUseInvalidSignature()
	if err != nil {
		return err
	}

	if useInvalid {
		if _, err := cryptorand.Read(depositData.Signature[:]); err != nil {
			return fmt.Errorf("failed to generate random invalid signature: %w", err)
		}

		t.logger.Debugf("generated deposit with invalid (random) signature for pubkey 0x%x", depositData.Pubkey)

		return nil
	}

	msgRoot := depositData.ToMessage().HashTreeRoot(tree.GetHashFn())

	var secKey hbls.SecretKey
	if err := secKey.Deserialize(validatorPrivkey.Marshal()); err != nil {
		return fmt.Errorf("cannot convert validator priv key")
	}

	clientPool := t.ctx.Scheduler.GetServices().ClientPool()
	genesis := clientPool.GetConsensusPool().GetBlockCache().GetGenesis()
	dom := common.ComputeDomain(common.DOMAIN_DEPOSIT, common.Version(genesis.GenesisForkVersion), common.Root{})
	msg := common.ComputeSigningRoot(msgRoot, dom)
	sig := secKey.SignHash(msg[:])
	copy(depositData.Signature[:], sig.Serialize())

	return nil
}

func (t *Task) shouldUseInvalidSignature() (bool, error) {
	if t.config.InvalidSigPercent <= 0 {
		return false, nil
	}

	var b [1]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		return false, fmt.Errorf("failed to read random byte: %w", err)
	}

	return int(b[0])%100 < t.config.InvalidSigPercent, nil
}

func (t *Task) mnemonicToSeed(mnemonic string) (seed []byte, err error) {
	mnemonic = strings.TrimSpace(mnemonic)
	if !bip39.IsMnemonicValid(mnemonic) {
		return nil, errors.New("mnemonic is not valid")
	}

	return bip39.NewSeed(mnemonic, ""), nil
}
