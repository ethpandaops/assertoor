package consensus

import (
	"testing"

	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/deneb"
	"github.com/ethpandaops/go-eth2-client/spec/electra"
	"github.com/stretchr/testify/require"
)

func testBlock(version spec.DataVersion, body *all.BeaconBlockBody) *all.SignedBeaconBlock {
	return &all.SignedBeaconBlock{
		Version: version,
		Message: &all.BeaconBlock{Version: version, Body: body},
	}
}

func testEnvelope(version spec.DataVersion) *all.SignedExecutionPayloadEnvelope {
	return &all.SignedExecutionPayloadEnvelope{
		Version: version,
		Message: &all.ExecutionPayloadEnvelope{
			Version: version,
			Payload: &all.ExecutionPayload{Version: version, BlockNumber: 42},
			ExecutionRequests: &all.ExecutionRequests{
				Version:  version,
				Deposits: []*electra.DepositRequest{{Index: 1}},
			},
		},
	}
}

func TestGetBlockBody(t *testing.T) {
	_, err := GetBlockBody(nil)
	require.Error(t, err)

	_, err = GetBlockBody(&all.SignedBeaconBlock{})
	require.Error(t, err)

	_, err = GetBlockBody(testBlock(spec.DataVersionFulu, nil))
	require.Error(t, err)

	body := &all.BeaconBlockBody{}
	got, err := GetBlockBody(testBlock(spec.DataVersionFulu, body))
	require.NoError(t, err)
	require.Same(t, body, got)
}

func TestBlockPayloadSource(t *testing.T) {
	// Before gloas the payload, requests and commitments are part of the block body.
	for _, version := range []spec.DataVersion{spec.DataVersionElectra, spec.DataVersionFulu} {
		t.Run(version.String(), func(t *testing.T) {
			block := testBlock(version, &all.BeaconBlockBody{
				ExecutionPayload:   &all.ExecutionPayload{BlockNumber: 7},
				ExecutionRequests:  &all.ExecutionRequests{Deposits: []*electra.DepositRequest{{}, {}}},
				BlobKZGCommitments: []deneb.KZGCommitment{{}, {}, {}},
			})

			// An envelope is ignored before gloas.
			payload, err := GetExecutionPayload(block, testEnvelope(version))
			require.NoError(t, err)
			require.Equal(t, uint64(7), payload.BlockNumber)

			requests, err := GetExecutionRequests(block, nil)
			require.NoError(t, err)
			require.Len(t, requests.Deposits, 2)

			commitments, err := GetBlobKZGCommitments(block)
			require.NoError(t, err)
			require.Len(t, commitments, 3)

			empty := testBlock(version, &all.BeaconBlockBody{})

			_, err = GetExecutionPayload(empty, nil)
			require.Error(t, err)

			_, err = GetExecutionRequests(empty, nil)
			require.Error(t, err)
		})
	}

	// From gloas onwards the payload and requests are part of the envelope and
	// the commitments are part of the bid.
	for _, version := range []spec.DataVersion{spec.DataVersionGloas, spec.DataVersionHeze, spec.DataVersionIzar} {
		t.Run(version.String(), func(t *testing.T) {
			block := testBlock(version, &all.BeaconBlockBody{
				SignedExecutionPayloadBid: &all.SignedExecutionPayloadBid{
					Message: &all.ExecutionPayloadBid{BlobKZGCommitments: []deneb.KZGCommitment{{}}},
				},
			})

			payload, err := GetExecutionPayload(block, testEnvelope(version))
			require.NoError(t, err)
			require.Equal(t, uint64(42), payload.BlockNumber)

			requests, err := GetExecutionRequests(block, testEnvelope(version))
			require.NoError(t, err)
			require.Len(t, requests.Deposits, 1)

			commitments, err := GetBlobKZGCommitments(block)
			require.NoError(t, err)
			require.Len(t, commitments, 1)

			_, err = GetExecutionPayload(block, nil)
			require.Error(t, err)

			_, err = GetExecutionRequests(block, &all.SignedExecutionPayloadEnvelope{Version: version})
			require.Error(t, err)

			_, err = GetBlobKZGCommitments(testBlock(version, &all.BeaconBlockBody{}))
			require.Error(t, err)
		})
	}

	_, err := GetExecutionPayload(nil, testEnvelope(spec.DataVersionGloas))
	require.Error(t, err)

	_, err = GetExecutionRequests(nil, testEnvelope(spec.DataVersionGloas))
	require.Error(t, err)
}
