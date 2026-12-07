package consensus

import (
	"errors"

	"github.com/ethpandaops/go-eth2-client/spec"
	"github.com/ethpandaops/go-eth2-client/spec/gloas"
)

func GetExecutionExtraData(v *spec.VersionedSignedBeaconBlock) ([]byte, error) {
	switch v.Version {
	case spec.DataVersionPhase0, spec.DataVersionAltair:
		return nil, errors.New("no execution payload before bellatrix")
	case spec.DataVersionBellatrix:
		if v.Bellatrix == nil || v.Bellatrix.Message == nil || v.Bellatrix.Message.Body == nil || v.Bellatrix.Message.Body.ExecutionPayload == nil {
			return nil, errors.New("no bellatrix block")
		}

		return v.Bellatrix.Message.Body.ExecutionPayload.ExtraData, nil
	case spec.DataVersionCapella:
		if v.Capella == nil || v.Capella.Message == nil || v.Capella.Message.Body == nil || v.Capella.Message.Body.ExecutionPayload == nil {
			return nil, errors.New("no capella block")
		}

		return v.Capella.Message.Body.ExecutionPayload.ExtraData, nil
	case spec.DataVersionDeneb:
		if v.Deneb == nil || v.Deneb.Message == nil || v.Deneb.Message.Body == nil || v.Deneb.Message.Body.ExecutionPayload == nil {
			return nil, errors.New("no deneb block")
		}

		return v.Deneb.Message.Body.ExecutionPayload.ExtraData, nil
	case spec.DataVersionElectra:
		if v.Electra == nil || v.Electra.Message == nil || v.Electra.Message.Body == nil || v.Electra.Message.Body.ExecutionPayload == nil {
			return nil, errors.New("no electra block")
		}

		return v.Electra.Message.Body.ExecutionPayload.ExtraData, nil
	case spec.DataVersionFulu:
		if v.Fulu == nil || v.Fulu.Message == nil || v.Fulu.Message.Body == nil || v.Fulu.Message.Body.ExecutionPayload == nil {
			return nil, errors.New("no fulu block")
		}

		return v.Fulu.Message.Body.ExecutionPayload.ExtraData, nil
	case spec.DataVersionGloas, spec.DataVersionHeze, spec.DataVersionPQ:
		return nil, errors.New("gloas extra data is in separate payload")
	case spec.DataVersionUnknown:
		return nil, errors.New("unknown version")
	}

	return nil, errors.New("unsupported version")
}

// GetPayloadEnvelope returns the message of a gloas+ execution payload envelope.
// PQ envelopes are returned in the gloas layout, without the execution requests
// that only PQ has (preregistrations and execution layer voluntary exits).
func GetPayloadEnvelope(v *spec.VersionedSignedExecutionPayloadEnvelope) *gloas.ExecutionPayloadEnvelope {
	if v == nil {
		return nil
	}

	switch v.Version {
	case spec.DataVersionGloas, spec.DataVersionHeze:
		if v.Gloas == nil {
			return nil
		}

		return v.Gloas.Message
	case spec.DataVersionPQ:
		if v.PQ == nil || v.PQ.Message == nil {
			return nil
		}

		msg := v.PQ.Message
		envelope := &gloas.ExecutionPayloadEnvelope{
			Payload:               msg.Payload,
			BuilderIndex:          msg.BuilderIndex,
			BeaconBlockRoot:       msg.BeaconBlockRoot,
			ParentBeaconBlockRoot: msg.ParentBeaconBlockRoot,
		}

		if msg.ExecutionRequests != nil {
			envelope.ExecutionRequests = &gloas.ExecutionRequests{
				Deposits:        msg.ExecutionRequests.Deposits,
				Withdrawals:     msg.ExecutionRequests.Withdrawals,
				Consolidations:  msg.ExecutionRequests.Consolidations,
				BuilderDeposits: msg.ExecutionRequests.BuilderDeposits,
				BuilderExits:    msg.ExecutionRequests.BuilderExits,
			}
		}

		return envelope
	case spec.DataVersionUnknown, spec.DataVersionPhase0, spec.DataVersionAltair, spec.DataVersionBellatrix,
		spec.DataVersionCapella, spec.DataVersionDeneb, spec.DataVersionElectra, spec.DataVersionFulu:
		return nil
	}

	return nil
}

// GetPayloadExtraData returns the extra data from a gloas+ execution payload envelope.
func GetPayloadExtraData(payload *gloas.ExecutionPayloadEnvelope) ([]byte, error) {
	if payload == nil || payload.Payload == nil {
		return nil, errors.New("no payload")
	}

	return payload.Payload.ExtraData, nil
}

func GetBlockBody(v *spec.VersionedSignedBeaconBlock) any {
	switch v.Version {
	case spec.DataVersionPhase0:
		return v.Phase0
	case spec.DataVersionAltair:
		return v.Altair
	case spec.DataVersionBellatrix:
		return v.Bellatrix
	case spec.DataVersionCapella:
		return v.Capella
	case spec.DataVersionDeneb:
		return v.Deneb
	case spec.DataVersionElectra:
		return v.Electra
	case spec.DataVersionFulu:
		return v.Fulu
	case spec.DataVersionGloas:
		return v.Gloas
	case spec.DataVersionHeze:
		return v.Heze
	case spec.DataVersionPQ:
		return v.PQ
	case spec.DataVersionUnknown:
		return nil
	}

	return nil
}
