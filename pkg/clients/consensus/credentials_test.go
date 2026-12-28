package consensus

import (
	"testing"

	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/bellatrix"
	"github.com/ethpandaops/go-eth2-client/spec/phase0"
	"github.com/stretchr/testify/require"
)

func TestValidatorWithdrawalCredentials(t *testing.T) {
	address := bellatrix.ExecutionAddress{0xaa, 19: 0xbb}
	withPrefix := func(prefix byte) []byte {
		return append(append([]byte{prefix}, make([]byte, 11)...), address[:]...)
	}

	tests := []struct {
		name      string
		validator *all.Validator
		expected  []byte
	}{
		{
			name:      "BeforeIzar",
			validator: &all.Validator{Version: spec.DataVersionHeze, WithdrawalCredentials: withPrefix(0x01), EffectiveBalance: 32_000_000_000},
			expected:  withPrefix(0x01),
		},
		{
			name:      "IzarCompounding",
			validator: &all.Validator{Version: spec.DataVersionIzar, ExecutionAddress: address, MaxEffectiveBalance: phase0.Gwei(8192_000_000_000)},
			expected:  withPrefix(0x02),
		},
		{
			name:      "IzarNotCompounding",
			validator: &all.Validator{Version: spec.DataVersionIzar, ExecutionAddress: address, MaxEffectiveBalance: minActivationBalance},
			expected:  withPrefix(0x01),
		},
		{
			// A validator that enters izar with BLS credentials gets no address.
			name:      "IzarWithoutAddress",
			validator: &all.Validator{Version: spec.DataVersionIzar, MaxEffectiveBalance: minActivationBalance},
			expected:  make([]byte, 32),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.expected, ValidatorWithdrawalCredentials(test.validator))
		})
	}
}
