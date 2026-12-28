package consensus

import (
	"encoding/json"
	"strings"
	"testing"

	v1 "github.com/ethpandaops/go-eth2-client/api/v1"
	v1all "github.com/ethpandaops/go-eth2-client/api/v1/all"
	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/izar"
	"github.com/ethpandaops/go-eth2-client/spec/phase0"
	"github.com/stretchr/testify/require"
)

func TestValidatorPubkey(t *testing.T) {
	key := all.PubKey{}
	for i := range key {
		key[i] = byte(i + 1)
	}

	tests := []struct {
		version spec.DataVersion
		size    int
	}{
		{version: spec.DataVersionPhase0, size: 48},
		{version: spec.DataVersionFulu, size: 48},
		{version: spec.DataVersionHeze, size: 48},
		{version: spec.DataVersionIzar, size: izar.XMSSPubKeySize},
	}

	for _, test := range tests {
		t.Run(test.version.String(), func(t *testing.T) {
			validator := &all.Validator{
				Version:               test.version,
				PublicKey:             key,
				WithdrawalCredentials: make([]byte, 32),
			}

			require.Equal(t, key[:test.size], ValidatorPubkey(validator))
			require.Len(t, ValidatorPubkeyString(validator), 2+2*test.size)

			// Requests name the validator by a 48-byte key: an XMSS key sits behind zero bytes.
			requestPubkey := ValidatorRequestPubkey(validator)
			require.Equal(t, key[:test.size], requestPubkey[48-test.size:])
			require.Equal(t, make([]byte, 48-test.size), requestPubkey[:48-test.size])

			// The validator is encoded in the layout of its fork, as the beacon API returns it.
			encoded, err := json.Marshal(&v1all.Validator{
				Index:     1,
				Status:    v1.ValidatorStateActiveOngoing,
				Validator: validator,
			})
			require.NoError(t, err)

			decoded := struct {
				Validator struct {
					Pubkey string `json:"pubkey"`
				} `json:"validator"`
			}{}
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			require.Equal(t, ValidatorPubkeyString(validator), decoded.Validator.Pubkey)

			roundtrip := &v1all.Validator{}
			require.NoError(t, json.Unmarshal(encoded, roundtrip))
			require.Equal(t, ValidatorPubkey(validator), ValidatorPubkey(roundtrip.Validator))
		})
	}
}

func TestParseRequestPubkey(t *testing.T) {
	key := all.PubKey{}
	for i := range key {
		key[i] = byte(i + 1)
	}

	for _, version := range []spec.DataVersion{spec.DataVersionFulu, spec.DataVersionIzar} {
		t.Run(version.String(), func(t *testing.T) {
			expected := RequestPubkey(&key, version)

			// The key as the beacon API returns it and as requests carry it are the same key.
			for _, input := range []string{PubkeyString(&key, version), expected.String(), expected.String()[2:]} {
				parsed, err := ParseRequestPubkey(input)
				require.NoError(t, err)
				require.Equal(t, expected, parsed)
				require.True(t, MatchesPubkey(input, expected))
				require.False(t, MatchesPubkey(input, phase0.BLSPubKey{1}))
			}
		})
	}

	for _, input := range []string{"", "0x", "0x1234", "0xzz", hexKey(32), hexKey(49)} {
		_, err := ParseRequestPubkey(input)
		require.Error(t, err, input)
		require.False(t, MatchesPubkey(input, phase0.BLSPubKey{}), input)
	}
}

func hexKey(size int) string {
	return "0x" + strings.Repeat("ab", size)
}

func TestBuilderAndHeaderEncoding(t *testing.T) {
	for _, version := range []spec.DataVersion{spec.DataVersionGloas, spec.DataVersionHeze, spec.DataVersionIzar} {
		t.Run(version.String(), func(t *testing.T) {
			builder := &all.Builder{Version: version, PublicKey: all.PubKey{1, 2, 3}}

			encoded, err := json.Marshal(builder)
			require.NoError(t, err)
			require.Contains(t, string(encoded), PubkeyString(&builder.PublicKey, version))

			header := &all.SignedBeaconBlockHeader{
				Version: version,
				Message: &phase0.BeaconBlockHeader{Slot: 5, ProposerIndex: 7},
			}

			for i := range header.Signature {
				header.Signature[i] = 0xab
			}

			encoded, err = json.Marshal(header)
			require.NoError(t, err)
			require.Contains(t, string(encoded), `"slot":"5"`)

			// The signature is encoded in the size of its fork: BLS before izar, XMSS from izar onwards.
			decoded := struct {
				Signature string `json:"signature"`
			}{}
			require.NoError(t, json.Unmarshal(encoded, &decoded))

			signatureSize := 96
			if version == spec.DataVersionIzar {
				signatureSize = len(header.Signature)
			}

			require.Len(t, decoded.Signature, 2+2*signatureSize)
		})
	}
}
