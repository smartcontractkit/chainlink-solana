package commoncodec_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/codec/encodings"
	"github.com/smartcontractkit/chainlink-common/pkg/codec/encodings/binary"

	commoncodec "github.com/smartcontractkit/chainlink-solana/pkg/solana/codec/common"
)

// oversizedLengthPrefix is a 4 byte Borsh length claiming math.MaxInt32 elements,
// followed by a single byte of payload.
var oversizedLengthPrefix = []byte{0xFF, 0xFF, 0xFF, 0x7F, 0x01}

func TestNewBoundedSlice_RejectsOversizedLengthWithoutAllocating(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	uint64Codec, err := builder.Uint(8)
	require.NoError(t, err)
	arrayCodec, err := encodings.NewArray(32, builder.Uint8())
	require.NoError(t, err)

	// a nested vector is only a 4 byte length prefix on the wire but a 24 byte
	// slice header in memory, so it must be bounded on the in-memory footprint
	nestedCodec, err := commoncodec.NewBoundedSlice(builder.Uint8(), builder)
	require.NoError(t, err)

	for _, tt := range []struct {
		name     string
		element  encodings.TypeCodec
		maxCount int
	}{
		{"vec of u8", builder.Uint8(), commoncodec.MaxAccountBytes},
		{"vec of u64", uint64Codec, commoncodec.MaxAccountBytes / 8},
		{"vec of [u8; 32]", arrayCodec, commoncodec.MaxAccountBytes / 32},
		{"vec of vec of u8", nestedCodec, commoncodec.MaxAccountBytes / 24},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			codec, err := commoncodec.NewBoundedSlice(tt.element, builder)
			require.NoError(t, err)

			_, _, err = codec.Decode(oversizedLengthPrefix)

			// The size-codec error shows that the account bound rejected the
			// prefix before the slice decoder could allocate any element storage.
			require.ErrorContains(t, err, "exceeds the maximum")
			require.ErrorContains(t, err, "2147483647")
			require.ErrorContains(t, err, fmt.Sprintf("maximum of %d", tt.maxCount))
			require.NotContains(t, err.Error(), "not enough bytes")

			// whatever the cap is, admitting that many elements must stay within
			// MaxAccountBytes of memory, not just of wire bytes
			elementBytes := int(tt.element.GetType().Size())
			require.LessOrEqual(t, tt.maxCount*elementBytes, commoncodec.MaxAccountBytes,
				"cap of %d elements of %d bytes exceeds the memory budget", tt.maxCount, elementBytes)
		})
	}
}

func TestNewBoundedSlice_WireFormatUnchanged(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	value := []byte{1, 2, 3, 4, 5}

	bounded, err := commoncodec.NewBoundedSlice(builder.Uint8(), builder)
	require.NoError(t, err)

	size, err := builder.Int(4)
	require.NoError(t, err)
	unbounded, err := encodings.NewSlice(builder.Uint8(), size)
	require.NoError(t, err)

	boundedBytes, err := bounded.Encode(value, nil)
	require.NoError(t, err)
	unboundedBytes, err := unbounded.Encode(value, nil)
	require.NoError(t, err)

	require.Equal(t, unboundedBytes, boundedBytes, "bounding the length prefix must not change the wire format")
	require.Equal(t, []byte{5, 0, 0, 0, 1, 2, 3, 4, 5}, boundedBytes)

	decoded, remaining, err := bounded.Decode(boundedBytes)
	require.NoError(t, err)
	require.Equal(t, value, decoded)
	require.Empty(t, remaining)
	require.Equal(t, unbounded.GetType(), bounded.GetType())
}

func TestNewBoundedSlice_AcceptsLengthAtLimit(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	codec, err := commoncodec.NewBoundedSlice(builder.Uint8(), builder)
	require.NoError(t, err)

	// a length exactly at the cap must pass the bound and fail only on short input,
	// proving the guard rejects on size rather than truncating valid payloads
	atLimit := []byte{0x00, 0x00, 0xA0, 0x00, 0x01}
	_, _, err = codec.Decode(atLimit)
	require.ErrorContains(t, err, "exceeds remaining input")
}

func TestCheckElementCount(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	uint64Codec, err := builder.Uint(8)
	require.NoError(t, err)

	require.NoError(t, commoncodec.CheckElementCount(32, builder.Uint8()))
	require.NoError(t, commoncodec.CheckElementCount(commoncodec.MaxAccountBytes, builder.Uint8()))

	require.ErrorContains(t, commoncodec.CheckElementCount(commoncodec.MaxAccountBytes+1, builder.Uint8()), "exceeds the maximum")
	require.ErrorContains(t, commoncodec.CheckElementCount(commoncodec.MaxAccountBytes, uint64Codec), "exceeds the maximum")
	require.ErrorContains(t, commoncodec.CheckElementCount(-1, builder.Uint8()), "less than zero")
	require.ErrorContains(t, commoncodec.CheckElementCount(1, nil), "must be non-nil")
}

func TestNewBoundedSlice_RejectsLengthExceedingRemainingInput(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	codec, err := commoncodec.NewBoundedSlice(builder.Uint64(), builder)
	require.NoError(t, err)

	// 4 elements of 8 bytes need 32 bytes, only 16 follow the prefix
	input := append([]byte{4, 0, 0, 0}, make([]byte, 16)...)
	_, _, err = codec.Decode(input)
	require.ErrorContains(t, err, "exceeds remaining input")

	input = append([]byte{2, 0, 0, 0}, make([]byte, 16)...)
	got, _, err := codec.Decode(input)
	require.NoError(t, err)
	require.Len(t, got, 2)
}

func TestNewBoundedString(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	codec, err := commoncodec.NewBoundedString(builder)
	require.NoError(t, err)

	encoded, err := codec.Encode("foo", nil)
	require.NoError(t, err)
	require.Equal(t, []byte{3, 0, 0, 0, 'f', 'o', 'o'}, encoded)

	got, _, err := codec.Decode(encoded)
	require.NoError(t, err)
	require.Equal(t, "foo", got)

	_, _, err = codec.Decode([]byte{0xFF, 0xFF, 0xFF, 0x7F})
	require.ErrorContains(t, err, "exceeds the maximum")
}

func TestCheckElementCount_RejectsZeroSizeElements(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	empty, err := encodings.NewArray(0, builder.Uint8())
	require.NoError(t, err)

	// an empty array is valid on its own, but not as the element of another array
	require.NoError(t, commoncodec.CheckElementCount(0, builder.Uint8()))
	require.ErrorContains(t, commoncodec.CheckElementCount(1, empty), "zero-size")

	// zero-size stays zero-size through nesting, which is what multiplied the counts
	nested, err := encodings.NewArray(commoncodec.MaxAccountBytes/4, empty)
	require.NoError(t, err)
	require.ErrorContains(t, commoncodec.CheckElementCount(commoncodec.MaxAccountBytes/4, nested), "zero-size")
}

func TestNewBoundedSlice_RejectsZeroSizeElements(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	empty, err := encodings.NewArray(0, builder.Uint8())
	require.NoError(t, err)

	_, err = commoncodec.NewBoundedSlice(empty, builder)
	require.ErrorContains(t, err, "zero-size")
}

func TestNewBoundedSlice_EveryElementConsumesInput(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	codec, err := commoncodec.NewBoundedSlice(builder.Uint8(), builder)
	require.NoError(t, err)

	// a prefix claiming 1000 elements with no bytes behind it must be rejected
	_, _, err = codec.Decode([]byte{0xE8, 0x03, 0x00, 0x00})
	require.ErrorContains(t, err, "exceeds remaining input")
}
