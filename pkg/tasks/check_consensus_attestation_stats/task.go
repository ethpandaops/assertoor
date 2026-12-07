package checkconsensusattestationstats

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/ethpandaops/assertoor/pkg/clients/consensus"
	"github.com/ethpandaops/assertoor/pkg/types"
	v1 "github.com/ethpandaops/go-eth2-client/api/v1"
	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/phase0"
	"github.com/prysmaticlabs/go-bitfield"
	"github.com/sirupsen/logrus"
)

var (
	TaskName       = "check_consensus_attestation_stats"
	TaskDescriptor = &types.TaskDescriptor{
		Name:        TaskName,
		Description: "Check attestation stats for consensus chain.",
		Category:    "consensus",
		Config:      DefaultConfig(),
		Outputs: []types.TaskOutputDefinition{
			{
				Name:        "lastCheckedEpoch",
				Type:        "uint64",
				Description: "The last epoch that was checked for attestation stats.",
			},
			{
				Name:        "validatorCount",
				Type:        "uint64",
				Description: "Number of active validators in the epoch.",
			},
			{
				Name:        "validatorBalance",
				Type:        "uint64",
				Description: "Total effective balance of active validators.",
			},
			{
				Name:        "targetVotes",
				Type:        "uint64",
				Description: "Number of correct target votes.",
			},
			{
				Name:        "targetVotesPercent",
				Type:        "float64",
				Description: "Percentage of correct target votes.",
			},
			{
				Name:        "headVotes",
				Type:        "uint64",
				Description: "Number of correct head votes.",
			},
			{
				Name:        "headVotesPercent",
				Type:        "float64",
				Description: "Percentage of correct head votes.",
			},
			{
				Name:        "totalVotes",
				Type:        "uint64",
				Description: "Total number of attestation votes.",
			},
			{
				Name:        "totalVotesPercent",
				Type:        "float64",
				Description: "Percentage of total attestation participation.",
			},
		},
		NewTask: NewTask,
	}
)

type Task struct {
	ctx             *types.TaskContext
	options         *types.TaskOptions
	config          Config
	logger          logrus.FieldLogger
	attesterDutyMap map[uint64]map[phase0.Root]*attesterDuties
	passedEpochs    uint64
	namePattern     *regexp.Regexp
}

type attesterDuties struct {
	validatorCount   uint64
	validatorBalance uint64
	duties           map[string][]*attesterDuty
}

type attesterDuty struct {
	validator uint64
	balance   uint64
	matches   bool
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
	if err := config.Validate(); err != nil {
		return err
	}

	t.config = config

	if config.ValidatorNamePattern != "" {
		t.namePattern = regexp.MustCompile(config.ValidatorNamePattern)
	}

	return nil
}

func (t *Task) Execute(ctx context.Context) error {
	consensusPool := t.ctx.Scheduler.GetServices().ClientPool().GetConsensusPool()

	blockSubscription := consensusPool.GetBlockCache().SubscribeBlockEvent(10)
	defer blockSubscription.Unsubscribe()

	wallclockSubscription := consensusPool.GetBlockCache().SubscribeWallclockEpochEvent(10)
	defer wallclockSubscription.Unsubscribe()

	_, currentEpoch, err := consensusPool.GetBlockCache().GetWallclock().Now()
	if err != nil {
		return fmt.Errorf("failed fetching wallclock: %w", err)
	}

	// start vote counting from next epoch as current epoch might be incomplete
	lastCheckedEpoch := currentEpoch.Number()

	t.logger.Infof("current epoch: %v, starting attestation aggregation at epoch %v", lastCheckedEpoch, lastCheckedEpoch+1)

	t.attesterDutyMap = map[uint64]map[phase0.Root]*attesterDuties{}

	defer func() {
		t.attesterDutyMap = nil
	}()

	// set cache follow distance to at least the last 4 epochs, so we can safely aggregate voting stats for epoch n-2
	specs := consensusPool.GetBlockCache().GetSpecs()
	consensusPool.GetBlockCache().SetMinFollowDistance(specs.SlotsPerEpoch * 4)

	checkCount := 0

	for {
		select {
		case block := <-blockSubscription.Channel():
			t.processBlock(ctx, block)

		case currentEpoch := <-wallclockSubscription.Channel():
			epoch := currentEpoch.Number()

			checkEpoch := epoch - 2
			if epoch < 2 || checkEpoch <= lastCheckedEpoch {
				break
			}

			checkCount++

			if done, err := t.runAttestationStatsCheck(ctx, checkEpoch, checkCount); done {
				return err
			}

			lastCheckedEpoch = checkEpoch

		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// committeeRequestTimeout bounds each attempt to load an epoch's committees.
const committeeRequestTimeout = 10 * time.Second

func (t *Task) processBlock(ctx context.Context, block *consensus.Block) {
	consensusPool := t.ctx.Scheduler.GetServices().ClientPool().GetConsensusPool()
	specs := consensusPool.GetBlockCache().GetSpecs()

	blockBody := block.AwaitBlock(ctx, 500*time.Millisecond)
	if blockBody == nil {
		return
	}

	parentBlock := consensusPool.GetBlockCache().GetCachedBlockByRoot(*block.GetParentRoot())
	if parentBlock == nil {
		return
	}

	currentBlockEpoch := uint64(block.Slot) / specs.SlotsPerEpoch
	parentBlockEpoch := uint64(parentBlock.Slot) / specs.SlotsPerEpoch

	if parentBlockEpoch == currentBlockEpoch {
		return
	}

	t.loadEpochDuties(ctx, currentBlockEpoch, parentBlock, block.GetSeenBy())
}

// loadEpochDuties loads the attester duties of epoch from the state of its
// dependent block (the last block before the epoch) into attesterDutyMap.
func (t *Task) loadEpochDuties(ctx context.Context, epoch uint64, dependentBlock *consensus.Block, seenBy []*consensus.Client) {
	consensusPool := t.ctx.Scheduler.GetServices().ClientPool().GetConsensusPool()

	if dependentBlock.GetHeader() == nil {
		return
	}

	parentStateRoot := dependentBlock.GetHeader().Message.StateRoot

	if t.attesterDutyMap[epoch] == nil {
		t.attesterDutyMap[epoch] = map[phase0.Root]*attesterDuties{}
	} else if t.attesterDutyMap[epoch][dependentBlock.Root] != nil {
		return
	}

	t.logger.Infof("loading epoch %v duties (dependent: %v)", epoch, dependentBlock.Root.String())

	validators := consensusPool.GetValidatorSet()
	if validators == nil {
		t.logger.Warnf("could not load validators for epoch %v", epoch)
		return
	}

	// Not every client serves non-finalized states (silver only serves the
	// finalized one), so try the clients that have seen the block first and
	// then the other ready clients, which may not have reported the block yet.
	// Each attempt is bounded, as this runs in the block event loop.
	candidates := seenBy

	for _, client := range consensusPool.GetAllEndpoints() {
		if consensusPool.IsClientReady(client) {
			candidates = append(candidates, client)
		}
	}

	var (
		committees []*v1.BeaconCommittee
		loaded     bool
	)

	triedClients := map[*consensus.Client]bool{}

	for _, client := range candidates {
		if triedClients[client] {
			continue
		}

		triedClients[client] = true

		reqCtx, cancel := context.WithTimeout(ctx, committeeRequestTimeout)

		var err error

		committees, err = client.GetRPCClient().GetCommitteeDuties(reqCtx, parentStateRoot.String(), epoch)

		cancel()

		if err == nil {
			loaded = true
			break
		}

		t.logger.Warnf("could not load epoch %v committees for state %v from %v: %v", epoch, parentStateRoot.String(), client.GetName(), err)
	}

	if !loaded {
		return
	}

	attesterDuties := &attesterDuties{
		duties: map[string][]*attesterDuty{},
	}

	for valIndex, validator := range validators {
		if !t.matchesValidator(uint64(valIndex)) {
			continue
		}

		if uint64(validator.Validator.ActivationEpoch) <= epoch && epoch < uint64(validator.Validator.ExitEpoch) {
			attesterDuties.validatorCount++
			attesterDuties.validatorBalance += uint64(validator.Validator.EffectiveBalance)
		}
	}

	for _, committee := range committees {
		for _, valIndex := range committee.Validators {
			valIndexU64 := uint64(valIndex)

			k := fmt.Sprintf("%v-%v", uint64(committee.Slot), uint64(committee.Index))
			if attesterDuties.duties[k] == nil {
				attesterDuties.duties[k] = make([]*attesterDuty, 0)
			}

			validator := validators[valIndex]
			attesterDuties.duties[k] = append(attesterDuties.duties[k], &attesterDuty{
				validator: valIndexU64,
				balance:   uint64(validator.Validator.EffectiveBalance),
				matches:   t.matchesValidator(valIndexU64),
			})
		}
	}

	t.attesterDutyMap[epoch][dependentBlock.Root] = attesterDuties
}

func (t *Task) matchesValidator(index uint64) bool {
	if t.namePattern == nil {
		return true
	}

	return t.namePattern.MatchString(t.ctx.Scheduler.GetServices().ValidatorNames().GetValidatorName(index))
}

func (t *Task) runAttestationStatsCheck(ctx context.Context, epoch uint64, checkCount int) (bool, error) {
	consensusPool := t.ctx.Scheduler.GetServices().ClientPool().GetConsensusPool()
	canonicalFork := consensusPool.GetCanonicalFork(1)

	epochVotes := t.aggregateEpochVotes(ctx, epoch)
	delete(t.attesterDutyMap, epoch)

	for _, epochVote := range epochVotes {
		isCanonical := consensusPool.GetBlockCache().IsCanonicalBlock(epochVote.headRoot, canonicalFork.Root)
		if !isCanonical {
			continue
		}

		result, reason := t.checkEpochVotes(epoch, epochVote)

		if result {
			t.passedEpochs++
			if t.passedEpochs >= t.config.MinCheckedEpochs {
				t.ctx.SetResult(types.TaskResultSuccess)
				t.ctx.ReportProgress(100, fmt.Sprintf("Attestation stats check passed for epoch %d", epoch))

				t.logger.Infof("epoch %v attestation check result: %v. passed checks: %v, want: %v", epoch, result, t.passedEpochs, t.config.MinCheckedEpochs)

				if !t.config.ContinueOnPass {
					return true, nil
				}
			} else {
				t.ctx.ReportProgress(0, fmt.Sprintf("Waiting for attestation stats... %d/%d (attempt %d)", t.passedEpochs, t.config.MinCheckedEpochs, checkCount))
			}
		} else {
			t.passedEpochs = 0
			t.logger.Infof("epoch %v attestation check failed: %v", epoch, reason)

			if t.config.FailOnCheckMiss {
				t.ctx.SetResult(types.TaskResultFailure)
				t.ctx.ReportProgress(0, fmt.Sprintf("Attestation stats check failed for epoch %d: %s", epoch, reason))

				t.logger.Infof("epoch %v attestation check result: %v. passed checks: %v, want: %v", epoch, result, t.passedEpochs, t.config.MinCheckedEpochs)

				return true, fmt.Errorf("attestation stats check failed for epoch %d: %s", epoch, reason)
			}

			t.ctx.SetResult(types.TaskResultNone)
			t.ctx.ReportProgress(0, fmt.Sprintf("Waiting for attestation stats, epoch %d failed: %s (attempt %d)", epoch, reason, checkCount))
		}

		t.logger.Infof("epoch %v attestation check result: %v. passed checks: %v, want: %v", epoch, result, t.passedEpochs, t.config.MinCheckedEpochs)

		break
	}

	return false, nil
}

func (t *Task) checkEpochVotes(epoch uint64, epochVote *epochVotes) (passed bool, reason string) {
	if epochVote.attesterDuties.validatorBalance == 0 {
		return false, "no active validators match"
	}

	targetPercent := float64(epochVote.currentEpoch.targetVoteAmount+epochVote.nextEpoch.targetVoteAmount) * 100.0 / float64(epochVote.attesterDuties.validatorBalance)
	headPercent := float64(epochVote.currentEpoch.headVoteAmount+epochVote.nextEpoch.headVoteAmount) * 100.0 / float64(epochVote.attesterDuties.validatorBalance)
	totalPercent := float64(epochVote.currentEpoch.totalVoteAmount+epochVote.nextEpoch.totalVoteAmount) * 100.0 / float64(epochVote.attesterDuties.validatorBalance)

	t.logger.Infof("Epoch %v votes [%v]", epoch, epochVote.headRoot.String())
	t.logger.Infof("epoch %v validators: %v (eff. balance: %v)", epoch, epochVote.attesterDuties.validatorCount, epochVote.attesterDuties.validatorBalance)
	t.logger.Infof("epoch %v target votes: %v (%.2f%%)", epoch, epochVote.currentEpoch.targetVoteCount+epochVote.nextEpoch.targetVoteCount, targetPercent)
	t.logger.Infof("epoch %v head votes: %v (%.2f%%)", epoch, epochVote.currentEpoch.headVoteCount+epochVote.nextEpoch.headVoteCount, headPercent)
	t.logger.Infof("epoch %v total votes: %v (%.2f%%)", epoch, epochVote.currentEpoch.totalVoteCount+epochVote.nextEpoch.totalVoteCount, totalPercent)

	t.ctx.Outputs.SetVar("lastCheckedEpoch", epoch)
	t.ctx.Outputs.SetVar("validatorCount", epochVote.attesterDuties.validatorCount)
	t.ctx.Outputs.SetVar("validatorBalance", epochVote.attesterDuties.validatorBalance)
	t.ctx.Outputs.SetVar("targetVotes", epochVote.currentEpoch.targetVoteCount+epochVote.nextEpoch.targetVoteCount)
	t.ctx.Outputs.SetVar("targetVotesPercent", targetPercent)
	t.ctx.Outputs.SetVar("headVotes", epochVote.currentEpoch.headVoteCount+epochVote.nextEpoch.headVoteCount)
	t.ctx.Outputs.SetVar("headVotesPercent", headPercent)
	t.ctx.Outputs.SetVar("totalVotes", epochVote.currentEpoch.totalVoteCount+epochVote.nextEpoch.totalVoteCount)
	t.ctx.Outputs.SetVar("totalVotesPercent", totalPercent)

	if t.config.MinTargetPercent > 0 && targetPercent < float64(t.config.MinTargetPercent) {
		return false, fmt.Sprintf("target votes %.2f%% < %v%%", targetPercent, t.config.MinTargetPercent)
	}

	if t.config.MaxTargetPercent < 100 && targetPercent > float64(t.config.MaxTargetPercent) {
		return false, fmt.Sprintf("target votes %.2f%% > %v%%", targetPercent, t.config.MaxTargetPercent)
	}

	if t.config.MinHeadPercent > 0 && headPercent < float64(t.config.MinHeadPercent) {
		return false, fmt.Sprintf("head votes %.2f%% < %v%%", headPercent, t.config.MinHeadPercent)
	}

	if t.config.MaxHeadPercent < 100 && headPercent > float64(t.config.MaxHeadPercent) {
		return false, fmt.Sprintf("head votes %.2f%% > %v%%", headPercent, t.config.MaxHeadPercent)
	}

	if t.config.MinTotalPercent > 0 && totalPercent < float64(t.config.MinTotalPercent) {
		return false, fmt.Sprintf("total votes %.2f%% < %v%%", totalPercent, t.config.MinTotalPercent)
	}

	if t.config.MaxTotalPercent < 100 && totalPercent > float64(t.config.MaxTotalPercent) {
		return false, fmt.Sprintf("total votes %.2f%% > %v%%", totalPercent, t.config.MaxTotalPercent)
	}

	return true, ""
}

type epochVotes struct {
	headRoot       phase0.Root
	dependentRoot  phase0.Root
	targetRoot     phase0.Root
	attesterDuties *attesterDuties
	currentEpoch   struct {
		targetVoteAmount uint64
		targetVoteCount  uint64
		headVoteAmount   uint64
		headVoteCount    uint64
		totalVoteAmount  uint64
		totalVoteCount   uint64
	}
	nextEpoch struct {
		targetVoteAmount uint64
		targetVoteCount  uint64
		headVoteAmount   uint64
		headVoteCount    uint64
		totalVoteAmount  uint64
		totalVoteCount   uint64
	}
	activityMap map[uint64]bool
}

func (t *Task) newEpochVotes(base *epochVotes) *epochVotes {
	votes := &epochVotes{
		activityMap: map[uint64]bool{},
	}

	if base != nil {
		votes.dependentRoot = base.dependentRoot
		votes.targetRoot = base.targetRoot
		votes.attesterDuties = base.attesterDuties
		votes.currentEpoch = base.currentEpoch
		votes.nextEpoch = base.nextEpoch

		for i, b := range base.activityMap {
			votes.activityMap[i] = b
		}
	}

	return votes
}

func (t *Task) aggregateEpochVotes(ctx context.Context, epoch uint64) []*epochVotes {
	t1 := time.Now()

	consensusBlockCache := t.ctx.Scheduler.GetServices().ClientPool().GetConsensusPool().GetBlockCache()
	specs := consensusBlockCache.GetSpecs()

	firstSlot := epoch * specs.SlotsPerEpoch
	lastSlot := firstSlot + (2 * specs.SlotsPerEpoch)

	allHeads := map[phase0.Root]bool{}
	allVotes := map[phase0.Root]*epochVotes{}

	for slot := firstSlot; slot <= lastSlot; slot++ {
		for _, block := range consensusBlockCache.GetCachedBlocksBySlot(phase0.Slot(slot)) {
			blockBody := block.AwaitBlock(ctx, 500*time.Millisecond)
			if blockBody == nil {
				continue
			}

			parentRoot := block.GetParentRoot()
			if parentRoot == nil {
				continue
			}

			parentVote, isOk := allVotes[*parentRoot]
			votes := t.newEpochVotes(parentVote)
			votes.headRoot = block.Root

			if !isOk {
				// The parent is inside the epoch when an earlier block of the epoch
				// was skipped, so resolve the epoch's dependent and target blocks
				// from the chain instead of using the parent.
				dependentRoot, targetRoot, found := epochBoundaryRoots(consensusBlockCache, block.Root, phase0.Slot(firstSlot))
				if !found {
					t.logger.Warnf("cannot find dependent block for epoch %v / head %v", epoch, block.Root.String())
					continue
				}

				votes.dependentRoot = dependentRoot
				votes.targetRoot = targetRoot

				votes.attesterDuties = t.attesterDutyMap[epoch][votes.dependentRoot]
				if votes.attesterDuties == nil {
					// Loading at the epoch boundary can fail when the beacon node has
					// not indexed the dependent state yet; it is available by now.
					if dependentBlock := consensusBlockCache.GetCachedBlockByRoot(votes.dependentRoot); dependentBlock != nil {
						t.loadEpochDuties(ctx, epoch, dependentBlock, block.GetSeenBy())
						votes.attesterDuties = t.attesterDutyMap[epoch][votes.dependentRoot]
					}
				}

				if votes.attesterDuties == nil {
					t.logger.Warnf("cannot find attestor duties for epoch %v / root %v", epoch, votes.dependentRoot.String())
					continue
				}
			} else if allHeads[*parentRoot] {
				delete(allHeads, *parentRoot)
			}

			allHeads[block.Root] = true
			allVotes[block.Root] = votes

			isNextEpoch := slot-firstSlot >= specs.SlotsPerEpoch

			attestationsVersioned, err := blockBody.Attestations()
			if err != nil {
				continue
			}

			for attIdx, att := range attestationsVersioned {
				attData, err1 := att.Data()
				if err1 != nil {
					continue
				}

				if uint64(attData.Slot)/specs.SlotsPerEpoch != epoch {
					continue
				}

				attAggregationBits, err := att.AggregationBits()
				if err != nil {
					continue
				}

				voteAmount := uint64(0)
				voteCount := uint64(0)

				if att.Version >= spec.DataVersionElectra {
					// EIP-7549 changes the attestation aggregation
					// there can now be attestations from all committees aggregated into a single attestation aggregate
					committeeBits, err := att.CommitteeBits()
					if err != nil {
						t.logger.Debugf("aggregateEpochVotes slot %v failed, can't get committeeBits for attestation %v: %v", slot, attIdx, err)
						continue
					}

					// committeeBits is a bitfield.Bitvector64, whose BitAt only works at
					// the mainnet 8-byte size; under smaller presets it is shorter, so we
					// test the bits length-agnostically (see committeeBitSet).
					committeeBitsBytes := []byte(committeeBits)

					aggregationBitsOffset := uint64(0)

					for committee := uint64(0); committee < specs.MaxCommitteesPerSlot; committee++ {
						if !committeeBitSet(committeeBitsBytes, committee) {
							continue
						}

						voteAmt, voteCnt, committeeSize := t.aggregateAttestationVotes(votes, uint64(attData.Slot), committee, attAggregationBits, aggregationBitsOffset)
						voteAmount += voteAmt
						voteCount += voteCnt
						aggregationBitsOffset += committeeSize
					}
				} else {
					// pre electra attestation aggregation
					voteAmt, voteCnt, _ := t.aggregateAttestationVotes(votes, uint64(attData.Slot), uint64(attData.Index), attAggregationBits, 0)
					voteAmount += voteAmt
					voteCount += voteCnt
				}

				if bytes.Equal(attData.Target.Root[:], votes.targetRoot[:]) {
					if isNextEpoch {
						votes.nextEpoch.targetVoteCount += voteCount
						votes.nextEpoch.targetVoteAmount += voteAmount
					} else {
						votes.currentEpoch.targetVoteCount += voteCount
						votes.currentEpoch.targetVoteAmount += voteAmount
					}
				}

				// A head vote matches the latest block at or before the attested slot.
				// That is the parent only when the attestation is included one slot
				// later; PQ needs at least two (MIN_ATTESTATION_INCLUSION_DELAY_PQ).
				headRoot, found := ancestorRootAtSlot(consensusBlockCache, *parentRoot, attData.Slot)
				if found && bytes.Equal(attData.BeaconBlockRoot[:], headRoot[:]) {
					if isNextEpoch {
						votes.nextEpoch.headVoteCount += voteCount
						votes.nextEpoch.headVoteAmount += voteAmount
					} else {
						votes.currentEpoch.headVoteCount += voteCount
						votes.currentEpoch.headVoteAmount += voteAmount
					}
				}

				if isNextEpoch {
					votes.nextEpoch.totalVoteCount += voteCount
					votes.nextEpoch.totalVoteAmount += voteAmount
				} else {
					votes.currentEpoch.totalVoteCount += voteCount
					votes.currentEpoch.totalVoteAmount += voteAmount
				}
			}
		}
	}

	votes := make([]*epochVotes, 0, len(allHeads))
	for root := range allHeads {
		votes = append(votes, allVotes[root])
	}

	t.logger.Debugf("aggregated epoch %v votes in %v", epoch, time.Since(t1))

	return votes
}

// epochBoundaryRoots returns the dependent block of the epoch starting at
// firstSlot (the latest block before it), whose state holds the epoch's
// duties, and the epoch's target block (the latest block at or before
// firstSlot), both on the chain of headRoot.
func epochBoundaryRoots(cache *consensus.BlockCache, headRoot phase0.Root, firstSlot phase0.Slot) (dependentRoot, targetRoot phase0.Root, found bool) {
	targetRoot, found = ancestorRootAtSlot(cache, headRoot, firstSlot)
	if !found || firstSlot == 0 {
		return targetRoot, targetRoot, found
	}

	dependentRoot, found = ancestorRootAtSlot(cache, headRoot, firstSlot-1)

	return dependentRoot, targetRoot, found
}

// ancestorRootAtSlot walks back from root to the latest cached block at or
// before slot and returns its root.
func ancestorRootAtSlot(cache *consensus.BlockCache, root phase0.Root, slot phase0.Slot) (phase0.Root, bool) {
	for {
		block := cache.GetCachedBlockByRoot(root)
		if block == nil {
			return phase0.Root{}, false
		}

		if block.Slot <= slot {
			return root, true
		}

		parentRoot := block.GetParentRoot()
		if parentRoot == nil {
			return phase0.Root{}, false
		}

		root = *parentRoot
	}
}

// committeeBitSet reports whether the committee-th bit is set in b.
func committeeBitSet(b []byte, committee uint64) bool {
	byteIdx := committee / 8
	return byteIdx < uint64(len(b)) && b[byteIdx]&(1<<(committee%8)) != 0
}

func (t *Task) aggregateAttestationVotes(votes *epochVotes, slot, committee uint64, aggregationBits bitfield.Bitfield, aggregationBitsOffset uint64) (voteAmount, voteCount, validatorCount uint64) {
	attKey := fmt.Sprintf("%v-%v", slot, committee)
	voteValidators := votes.attesterDuties.duties[attKey]

	for bitIdx, attDuty := range voteValidators {
		validatorIdx := attDuty.validator
		if attDuty.matches && aggregationBits.BitAt(uint64(bitIdx)+aggregationBitsOffset) {
			if votes.activityMap[validatorIdx] {
				continue
			}

			voteAmount += attDuty.balance
			voteCount++
			votes.activityMap[validatorIdx] = true
		}
	}

	validatorCount = uint64(len(voteValidators))

	return
}
