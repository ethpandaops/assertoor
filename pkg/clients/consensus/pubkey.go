package consensus

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/izar"
	"github.com/ethpandaops/go-eth2-client/spec/phase0"
)

// PubkeyBytes returns a fork-agnostic public key in the size of its fork: the
// XMSS key from izar onwards and the 48-byte BLS key before.
func PubkeyBytes(key *all.PubKey, version spec.DataVersion) []byte {
	if version == spec.DataVersionIzar {
		return key[:izar.XMSSPubKeySize]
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

// RequestPubkey returns a public key in the 48-byte layout that execution layer
// requests name a validator or builder by: the BLS key before izar, and the XMSS
// key behind the zero byte deposit prefix from izar onwards.
func RequestPubkey(key *all.PubKey, version spec.DataVersion) phase0.BLSPubKey {
	if version == spec.DataVersionIzar {
		return izar.XMSSPubKey(key[:izar.XMSSPubKeySize]).DepositPubKey()
	}

	return phase0.BLSPubKey(*key)
}

// ParseRequestPubkey parses a hex encoded public key into the 48-byte layout of
// RequestPubkey. It takes the key as the beacon API returns it, so a bare XMSS
// key, or in the request layout.
func ParseRequestPubkey(pubkey string) (phase0.BLSPubKey, error) {
	key, err := hex.DecodeString(strings.TrimPrefix(pubkey, "0x"))
	if err != nil {
		return phase0.BLSPubKey{}, fmt.Errorf("invalid public key: %w", err)
	}

	switch len(key) {
	case phase0.PublicKeyLength:
		return phase0.BLSPubKey(key), nil
	case izar.XMSSPubKeySize:
		return izar.XMSSPubKey(key).DepositPubKey(), nil
	default:
		return phase0.BLSPubKey{}, fmt.Errorf("invalid public key length: %d (want %d or %d)", len(key), phase0.PublicKeyLength, izar.XMSSPubKeySize)
	}
}

// MatchesPubkey reports whether a hex encoded public key, in either form that
// ParseRequestPubkey takes, names the given key.
func MatchesPubkey(pubkey string, requestPubkey phase0.BLSPubKey) bool {
	parsed, err := ParseRequestPubkey(pubkey)
	return err == nil && parsed == requestPubkey
}

// ValidatorRequestPubkey returns the public key that execution layer requests
// name a validator by.
func ValidatorRequestPubkey(validator *all.Validator) phase0.BLSPubKey {
	return RequestPubkey(&validator.PublicKey, validator.Version)
}
