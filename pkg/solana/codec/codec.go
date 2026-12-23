package codec

import (
	"fmt"

	"github.com/smartcontractkit/chainlink-common/pkg/codec/encodings"

	commoncodec "github.com/smartcontractkit/chainlink-common/pkg/codec"
	commontypes "github.com/smartcontractkit/chainlink-common/pkg/types"

	solcommoncodec "github.com/smartcontractkit/chainlink-solana/pkg/solana/codec/common"
	codecv1 "github.com/smartcontractkit/chainlink-solana/pkg/solana/codec/v1"
	codecv2 "github.com/smartcontractkit/chainlink-solana/pkg/solana/codec/v2"
	"github.com/smartcontractkit/chainlink-solana/pkg/solana/logpoller/types"
)

// NewEventCodecEntry creates a codec entry for decoding event data from a filter.
// It tries codecv2 (Anchor 0.30+) first, then falls back to codec (legacy Anchor).
// If ContractIdl is empty but EventIdl is provided, it uses the legacy EventIdl approach.
func NewEventCodecEntry(filter types.Filter, includeDiscriminator bool, mod commoncodec.Modifier, builder encodings.Builder) (entry solcommoncodec.Entry, err error) {
	defer func() {
		if r := recover(); r != nil {
			entry, err = nil, fmt.Errorf("%w: panic while creating event codec entry for %q: %v", commontypes.ErrInvalidConfig, filter.EventName, r)
		}
	}()

	if filter.ContractIdl != "" {
		// Try codecv2 first (Anchor 0.30+ IDL format)
		entry, v2Err := codecv2.NewEventArgsEntryWrapper(filter.EventName, filter.ContractIdl, includeDiscriminator, mod, builder)
		if v2Err == nil {
			return entry, nil
		}
		// Fall back to codec (legacy Anchor IDL format)
		entry, v1Err := codecv1.NewEventArgsEntryWrapper(filter.EventName, filter.ContractIdl, includeDiscriminator, mod, builder)
		if v1Err != nil {
			return nil, fmt.Errorf("failed to create event codec entry: v2 err: %w, v1 err: %w", v2Err, v1Err)
		}
		return entry, nil
	}

	// Backward compatibility: use legacy EventIdl if ContractIdl is empty
	//nolint:staticcheck // intentional use of deprecated EventIdl for backward compatibility
	entry, err = codecv1.NewEventArgsEntry(filter.EventName, codecv1.EventIDLTypes(filter.EventIdl), includeDiscriminator, mod, builder)
	if err != nil {
		return nil, fmt.Errorf("failed to create event codec entry from EventIdl: %w", err)
	}

	return entry, nil
}
