package consensus

import (
	"github.com/ethpandaops/go-eth2-client/spec/all"
	"github.com/ethpandaops/go-eth2-client/spec/gloas"
)

// BuilderInfo wraps a fork-agnostic builder with its index in the builder list.
type BuilderInfo struct {
	Index   gloas.BuilderIndex
	Builder *all.Builder
}
