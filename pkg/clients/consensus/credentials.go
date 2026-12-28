package consensus

import (
	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/bellatrix"
	"github.com/ethpandaops/go-eth2-client/spec/phase0"
)

const (
	blsWithdrawalPrefix         = 0x00
	eth1AddressWithdrawalPrefix = 0x01
	compoundingWithdrawalPrefix = 0x02

	// minActivationBalance is MIN_ACTIVATION_BALANCE, the maximum effective
	// balance of a validator that does not compound.
	minActivationBalance phase0.Gwei = 32_000_000_000
)

// ValidatorWithdrawalCredentials returns the withdrawal credentials of a
// validator. Izar replaces them with an execution address and a maximum effective
// balance, from which this builds the credentials the validator would have had:
// compounding if it can grow beyond the activation balance, and BLS credentials
// if it has no execution address.
func ValidatorWithdrawalCredentials(validator *all.Validator) []byte {
	if validator.Version != spec.DataVersionIzar {
		return validator.WithdrawalCredentials
	}

	credentials := make([]byte, 32)

	switch {
	case validator.ExecutionAddress == bellatrix.ExecutionAddress{}:
		credentials[0] = blsWithdrawalPrefix
	case validator.MaxEffectiveBalance > minActivationBalance:
		credentials[0] = compoundingWithdrawalPrefix
	default:
		credentials[0] = eth1AddressWithdrawalPrefix
	}

	copy(credentials[12:], validator.ExecutionAddress[:])

	return credentials
}
