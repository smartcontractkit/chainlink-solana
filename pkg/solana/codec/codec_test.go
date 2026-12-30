package codec_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/codec/encodings/binary"
	commontypes "github.com/smartcontractkit/chainlink-common/pkg/types"

	"github.com/smartcontractkit/chainlink-solana/pkg/solana/codec"
	"github.com/smartcontractkit/chainlink-solana/pkg/solana/logpoller/types"
)

func TestNewEventCodecEntry_V1StructWithoutFields(t *testing.T) {
	t.Parallel()

	for name, typeDef := range map[string]string{
		"missing fields": `{"kind":"struct"}`,
		"null fields":    `{"kind":"struct","fields":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			idl := `{"version":"0.1.0","name":"test","instructions":[],"events":[{"name":"Ev","fields":[{"name":"y","type":{"defined":"Inner"},"index":false}]}],"types":[{"name":"Inner","type":` + typeDef + `}]}`
			_, err := codec.NewEventCodecEntry(types.Filter{EventName: "Ev", ContractIdl: idl}, true, nil, binary.LittleEndian())
			require.ErrorIs(t, err, commontypes.ErrInvalidConfig)
			// the explicit check must reject this, not the recover in NewEventCodecEntry
			require.ErrorContains(t, err, `struct type "Inner" has no fields defined`)
		})
	}
}

func TestNewEventCodecEntry_RecoversPanic(t *testing.T) {
	t.Parallel()

	idl := `{"instructions":[],"events":[{"name":"Ev","discriminator":[1,2,3,4,5,6,7,8]}],"types":[{"name":"Ev","type":{"kind":"struct","fields":[{"name":"y","type":"u8"}]}}]}`
	require.NotPanics(t, func() {
		// a nil builder panics as soon as a field codec is built
		entry, err := codec.NewEventCodecEntry(types.Filter{EventName: "Ev", ContractIdl: idl}, true, nil, nil)
		require.ErrorIs(t, err, commontypes.ErrInvalidConfig)
		require.ErrorContains(t, err, "panic while creating event codec entry")
		require.Nil(t, entry)
	})
}
