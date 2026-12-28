package checkconsensusattestationstats

import (
	"context"
	"testing"

	"github.com/ethpandaops/assertoor/pkg/clients/consensus"
	"github.com/ethpandaops/assertoor/pkg/types"
	"github.com/ethpandaops/assertoor/pkg/vars"
	v1 "github.com/ethpandaops/go-eth2-client/api/v1"
	v1all "github.com/ethpandaops/go-eth2-client/api/v1/all"
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/phase0"
	"github.com/prysmaticlabs/go-bitfield"
	"github.com/sirupsen/logrus"
)

func newTestTask(config *Config) *Task {
	return &Task{
		ctx:    &types.TaskContext{Outputs: vars.NewVariables(nil)},
		config: *config,
		logger: logrus.New(),
	}
}

func TestAggregateAttestationVotesSkipsUnmatchedValidators(t *testing.T) {
	config := DefaultConfig()
	task := newTestTask(&config)
	votes := task.newEpochVotes(nil)
	votes.attesterDuties = &attesterDuties{
		duties: map[string][]*attesterDuty{
			"8-0": {
				{validator: 1, balance: 32, matches: true},
				{validator: 2, balance: 32, matches: false},
				{validator: 3, balance: 32, matches: true},
			},
		},
	}

	bits := bitfield.NewBitlist(3)
	bits.SetBitAt(0, true)
	bits.SetBitAt(1, true)

	amount, count, size := task.aggregateAttestationVotes(votes, 8, 0, bits, 0)
	if amount != 32 || count != 1 || size != 3 {
		t.Fatalf("got amount=%d count=%d size=%d, want 32/1/3", amount, count, size)
	}
}

func TestCheckEpochVotesReason(t *testing.T) {
	config := DefaultConfig()
	config.MinTargetPercent = 98
	task := newTestTask(&config)

	votes := task.newEpochVotes(nil)
	votes.attesterDuties = &attesterDuties{validatorCount: 4, validatorBalance: 100}
	votes.currentEpoch.targetVoteAmount = 94

	passed, reason := task.checkEpochVotes(10, votes)
	if passed || reason != "target votes 94.00% < 98%" {
		t.Fatalf("got passed=%v reason=%q", passed, reason)
	}

	votes.attesterDuties = &attesterDuties{}

	passed, reason = task.checkEpochVotes(10, votes)
	if passed || reason != "no active validators match" {
		t.Fatalf("got passed=%v reason=%q", passed, reason)
	}
}

func TestAncestorRootAtSlot(t *testing.T) {
	cache, err := consensus.NewBlockCache(context.Background(), logrus.New(), 64)
	if err != nil {
		t.Fatalf("failed creating block cache: %v", err)
	}

	// Chain 3 <- 4 <- 6 <- 7: slot 5 is missed.
	roots := map[phase0.Slot]phase0.Root{3: {3}, 4: {4}, 6: {6}, 7: {7}}
	parents := map[phase0.Slot]phase0.Slot{4: 3, 6: 4, 7: 6}

	for slot, root := range roots {
		block, _ := cache.AddBlock(root, slot)
		block.SetHeader(&all.SignedBeaconBlockHeader{Message: &phase0.BeaconBlockHeader{
			Slot:       slot,
			ParentRoot: roots[parents[slot]],
		}})
	}

	tests := []struct {
		from, slot phase0.Slot
		want       phase0.Root
		found      bool
	}{
		// Inclusion delay 2 (PQ): an attestation for slot 6 included in the
		// block after 7 must match slot 6, not the parent at slot 7.
		{from: 7, slot: 6, want: roots[6], found: true},
		// A missed slot votes for the latest block before it.
		{from: 7, slot: 5, want: roots[4], found: true},
		{from: 6, slot: 6, want: roots[6], found: true},
		// Walking past the cached chain finds nothing.
		{from: 4, slot: 1, found: false},
	}

	for _, test := range tests {
		got, found := ancestorRootAtSlot(cache, roots[test.from], test.slot)
		if found != test.found || got != test.want {
			t.Errorf("ancestorRootAtSlot(%v, %v) = %x/%v, want %x/%v", test.from, test.slot, got[:1], found, test.want[:1], test.found)
		}
	}

	boundaryTests := []struct {
		name                      string
		head, firstSlot           phase0.Slot
		wantDependent, wantTarget phase0.Root
	}{
		// The epoch's first block (slot 6) was skipped, so the next block's
		// parent is inside the epoch. Duties still come from slot 4 and the
		// target stays slot 6, not the parent.
		{name: "SkippedFirstBlock", head: 7, firstSlot: 6, wantDependent: roots[4], wantTarget: roots[6]},
		// The epoch's first slot is missed: the target is the dependent block.
		{name: "MissedFirstSlot", head: 7, firstSlot: 5, wantDependent: roots[4], wantTarget: roots[4]},
	}

	for _, test := range boundaryTests {
		dependent, target, found := epochBoundaryRoots(cache, roots[test.head], test.firstSlot)
		if !found || dependent != test.wantDependent || target != test.wantTarget {
			t.Errorf("%v: epochBoundaryRoots = %x/%x/%v, want %x/%x", test.name, dependent[:1], target[:1], found, test.wantDependent[:1], test.wantTarget[:1])
		}
	}
}

// From izar onwards only the epoch's attesting set has a duty, so participation
// has to be measured against it rather than against every active validator.
func TestNewAttesterDutiesCountsValidatorsWithDuty(t *testing.T) {
	validators := map[phase0.ValidatorIndex]*v1all.Validator{}
	for index, balance := range []phase0.Gwei{32, 2048, 64, 8192} {
		validators[phase0.ValidatorIndex(index)] = &v1all.Validator{
			Validator: &all.Validator{EffectiveBalance: balance},
		}
	}

	duties := (&Task{}).newAttesterDuties([]*v1.BeaconCommittee{
		{Slot: 32, Index: 0, Validators: []phase0.ValidatorIndex{3}},
		{Slot: 33, Index: 0, Validators: []phase0.ValidatorIndex{0}},
	}, validators)

	if duties.validatorCount != 2 {
		t.Errorf("validatorCount = %d, want 2", duties.validatorCount)
	}

	if duties.validatorBalance != 8224 {
		t.Errorf("validatorBalance = %d, want 8224", duties.validatorBalance)
	}
}
