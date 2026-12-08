package consensus

import (
	"errors"

	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/deneb"
)

// GetBlockBody returns the body of a block, or an error if the block is incomplete.
func GetBlockBody(block *all.SignedBeaconBlock) (*all.BeaconBlockBody, error) {
	if block == nil || block.Message == nil || block.Message.Body == nil {
		return nil, errors.New("no block body")
	}

	return block.Message.Body, nil
}

// GetExecutionPayload returns the execution payload of a block. From gloas
// onwards it is part of the execution payload envelope, before that it is part
// of the beacon block body.
func GetExecutionPayload(
	block *all.SignedBeaconBlock,
	envelope *all.SignedExecutionPayloadEnvelope,
) (*all.ExecutionPayload, error) {
	if block == nil {
		return nil, errors.New("no block")
	}

	if block.Version >= spec.DataVersionGloas {
		if envelope == nil || envelope.Message == nil {
			return nil, errors.New("no payload envelope")
		}

		if envelope.Message.Payload == nil {
			return nil, errors.New("no execution payload in payload envelope")
		}

		return envelope.Message.Payload, nil
	}

	body, err := GetBlockBody(block)
	if err != nil {
		return nil, err
	}

	if body.ExecutionPayload == nil {
		return nil, errors.New("no execution payload in block")
	}

	return body.ExecutionPayload, nil
}

// GetExecutionRequests returns the EIP-7685 execution requests of a block. From
// gloas onwards they are part of the execution payload envelope, before that
// they are part of the beacon block body.
func GetExecutionRequests(
	block *all.SignedBeaconBlock,
	envelope *all.SignedExecutionPayloadEnvelope,
) (*all.ExecutionRequests, error) {
	if block == nil {
		return nil, errors.New("no block")
	}

	if block.Version >= spec.DataVersionGloas {
		if envelope == nil || envelope.Message == nil {
			return nil, errors.New("no payload envelope")
		}

		if envelope.Message.ExecutionRequests == nil {
			return nil, errors.New("no execution requests in payload envelope")
		}

		return envelope.Message.ExecutionRequests, nil
	}

	body, err := GetBlockBody(block)
	if err != nil {
		return nil, err
	}

	if body.ExecutionRequests == nil {
		return nil, errors.New("no execution requests in block")
	}

	return body.ExecutionRequests, nil
}

// GetBlobKZGCommitments returns the blob KZG commitments of a block. From gloas
// onwards they are part of the execution payload bid, before that they are part
// of the beacon block body.
func GetBlobKZGCommitments(block *all.SignedBeaconBlock) ([]deneb.KZGCommitment, error) {
	body, err := GetBlockBody(block)
	if err != nil {
		return nil, err
	}

	if block.Version >= spec.DataVersionGloas {
		if body.SignedExecutionPayloadBid == nil || body.SignedExecutionPayloadBid.Message == nil {
			return nil, errors.New("no execution payload bid in block")
		}

		return body.SignedExecutionPayloadBid.Message.BlobKZGCommitments, nil
	}

	return body.BlobKZGCommitments, nil
}
