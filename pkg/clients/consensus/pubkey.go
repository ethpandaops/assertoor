package consensus

import (
	"fmt"

	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/pq"
)

// PubkeyBytes returns a fork-agnostic public key in the size of its fork: the
// 32-byte XMSS key from pq onwards and the 48-byte BLS key before.
func PubkeyBytes(key *all.PubKey, version spec.DataVersion) []byte {
	if version == spec.DataVersionPQ {
		return key[:pq.XMSSPubKeySize]
	}

	return key[:]
}

// PubkeyString returns the 0x-prefixed hex encoding of PubkeyBytes.
func PubkeyString(key *all.PubKey, version spec.DataVersion) string {
	return fmt.Sprintf("%#x", PubkeyBytes(key, version))
}

// ValidatorPubkey returns the public key of a validator in the size of its fork.
func ValidatorPubkey(validator *all.Validator) []byte {
	return PubkeyBytes(&validator.PublicKey, validator.Version)
}

// ValidatorPubkeyString returns the 0x-prefixed hex encoding of ValidatorPubkey.
func ValidatorPubkeyString(validator *all.Validator) string {
	return PubkeyString(&validator.PublicKey, validator.Version)
}
