package commoncodec

import (
	"fmt"
	"reflect"

	"github.com/smartcontractkit/chainlink-common/pkg/codec/encodings"
	"github.com/smartcontractkit/chainlink-common/pkg/types"
)

// MaxAccountBytes is the Solana per-account data limit. No legitimate account
// payload or program event payload can exceed it, so it doubles as an upper
// bound on the byte footprint of any single decoded vector.
const MaxAccountBytes = 10 * 1024 * 1024

// minVariableElementBytes is the smallest on-wire footprint of an element whose
// size is not fixed. Variable-size elements (nested vectors, strings) always
// carry at least their own 4 byte length prefix.
const minVariableElementBytes = 4

// minWireElementBytes returns a lower bound on the encoded size of one element.
// Fixed-size elements report their exact size. Variable-size elements are bounded
// by one byte, the smallest footprint any of them (an option tag, an enum
// discriminant, a length prefix) can have. Callers must reject zero-size elements
// first (see checkNonZeroSizeElement), so the result is always at least one.
func minWireElementBytes(element encodings.TypeCodec) int {
	if fixed, err := element.FixedSize(); err == nil {
		return fixed
	}

	return 1
}

// checkNonZeroSizeElement rejects elements that occupy no bytes on the wire (an
// empty array, an empty struct, or any array or struct made only of those).
func checkNonZeroSizeElement(element encodings.TypeCodec) error {
	if fixed, err := element.FixedSize(); err == nil && fixed == 0 {
		return fmt.Errorf("%w: zero-size array and vector elements are not supported", types.ErrInvalidConfig)
	}

	return nil
}

// maxElementCount returns the largest number of elements of the given type that
// can fit within MaxAccountBytes.
//
// The bound is taken over both the on-wire and the in-memory footprint of an
// element, whichever is larger. They diverge for elements without a fixed size:
// a nested vector occupies only a 4 byte length prefix on the wire but a 24 byte
// slice header in memory, so sizing on the wire footprint alone would allow an
// allocation several times over MaxAccountBytes.
func maxElementCount(element encodings.TypeCodec) int {
	elementBytes := minVariableElementBytes
	if fixed, err := element.FixedSize(); err == nil && fixed > 0 {
		elementBytes = fixed
	}

	if inMemory := int(element.GetType().Size()); inMemory > elementBytes {
		elementBytes = inMemory
	}

	return MaxAccountBytes / elementBytes
}

// CheckElementCount reports whether count elements of the given type fit within
// MaxAccountBytes. Use it where the count is known at construction time, such as
// a fixed array length taken from an IDL; slices bound their wire length through
// NewBoundedSize instead.
func CheckElementCount(count int, element encodings.TypeCodec) error {
	if element == nil {
		return fmt.Errorf("%w: element codec must be non-nil", types.ErrInvalidConfig)
	}

	if err := checkNonZeroSizeElement(element); err != nil {
		return err
	}

	limit := maxElementCount(element)
	if count > limit {
		return fmt.Errorf("%w: element count %d exceeds the maximum of %d for solana data", types.ErrInvalidConfig, count, limit)
	}
	if count < 0 {
		return fmt.Errorf("%w: element count %d cannot be less than zero", types.ErrInvalidConfig, count)
	}

	return nil
}

// NewBoundedSize wraps the length-prefix codec of a slice so that an element
// count whose implied byte footprint exceeds MaxAccountBytes is rejected while
// decoding the prefix itself.
//
// The prefix is also checked against the input that follows it: count elements
// need at least count times their minimum wire size in bytes. encodings.NewSlice
// calls reflect.MakeSlice with the decoded count before reading any element, so
// rejecting here keeps a short payload from forcing an allocation larger than
// the data supplied. The in-memory bound applies even when enough bytes exist.
//
// The wire format is unchanged: encoding delegates to the wrapped codec.
func NewBoundedSize(size, element encodings.TypeCodec) (encodings.TypeCodec, error) {
	if size == nil || element == nil {
		return nil, fmt.Errorf("%w: size and element codecs must be non-nil", types.ErrInvalidConfig)
	}

	if err := checkNonZeroSizeElement(element); err != nil {
		return nil, err
	}

	return &boundedSize{
		sizeEncoder:  size,
		maxCount:     maxElementCount(element),
		minWireBytes: minWireElementBytes(element),
	}, nil
}

type boundedSize struct {
	sizeEncoder encodings.TypeCodec
	maxCount    int
	// minWireBytes is the least number of encoded bytes one element occupies.
	minWireBytes int
}

var _ encodings.TypeCodec = &boundedSize{}

func (b *boundedSize) Encode(value any, into []byte) ([]byte, error) {
	return b.sizeEncoder.Encode(value, into)
}

func (b *boundedSize) Decode(encoded []byte) (any, []byte, error) {
	value, bytes, err := b.sizeEncoder.Decode(encoded)
	if err != nil {
		return nil, nil, err
	}

	count, ok := value.(int)
	if !ok {
		return nil, nil, fmt.Errorf("%w: %T is not an int indicating the size", types.ErrInternal, value)
	}
	if count < 0 {
		return nil, nil, fmt.Errorf("%w: element count %d cannot be less than zero", types.ErrInvalidConfig, count)
	}
	if count > b.maxCount {
		return nil, nil, fmt.Errorf("%w: element count %d exceeds the maximum of %d for solana data", types.ErrInvalidEncoding, count, b.maxCount)
	}

	if b.minWireBytes > 0 && count > len(bytes)/b.minWireBytes {
		return nil, nil, fmt.Errorf("%w: slice length %d exceeds remaining input of %d bytes", types.ErrInvalidEncoding, count, len(bytes))
	}

	return value, bytes, nil
}

// GetType must report int, otherwise encodings.NewSlice rejects this as a size codec.
func (b *boundedSize) GetType() reflect.Type {
	return b.sizeEncoder.GetType()
}

func (b *boundedSize) Size(val int) (int, error) {
	return b.sizeEncoder.Size(val)
}

// FixedSize must delegate, as encodings.slice.Encode relies on it.
func (b *boundedSize) FixedSize() (int, error) {
	return b.sizeEncoder.FixedSize()
}

// NewBoundedSlice builds a slice codec with a 4 byte Borsh length prefix that is
// bounded by MaxAccountBytes.
func NewBoundedSlice(element encodings.TypeCodec, builder encodings.Builder) (encodings.TypeCodec, error) {
	size, err := builder.Int(4)
	if err != nil {
		return nil, err
	}

	bounded, err := NewBoundedSize(size, element)
	if err != nil {
		return nil, err
	}

	return encodings.NewSlice(element, bounded)
}

// NewBoundedString builds a string codec with a 4 byte Borsh length prefix whose
// length is bounded like NewBoundedSlice. Builder.String wraps an unbounded
// encodings.NewSlice, so a 4 byte prefix could allocate up to 4 GiB.
func NewBoundedString(builder encodings.Builder) (encodings.TypeCodec, error) {
	bytesCodec, err := NewBoundedSlice(builder.Uint8(), builder)
	if err != nil {
		return nil, err
	}

	return &boundedString{codec: bytesCodec}, nil
}

type boundedString struct {
	codec encodings.TypeCodec
}

var _ encodings.TypeCodec = &boundedString{}

func (s *boundedString) Encode(value any, into []byte) ([]byte, error) {
	str, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("%w: expected string, got %T", types.ErrInvalidType, value)
	}

	return s.codec.Encode([]byte(str), into)
}

func (s *boundedString) Decode(encoded []byte) (any, []byte, error) {
	value, remaining, err := s.codec.Decode(encoded)
	if err != nil {
		return nil, nil, err
	}

	return string(value.([]byte)), remaining, nil
}

func (s *boundedString) GetType() reflect.Type {
	return reflect.TypeFor[string]()
}

func (s *boundedString) Size(_ int) (int, error) {
	return 0, fmt.Errorf("%w: strings are not sized by number of items", types.ErrInvalidType)
}

func (s *boundedString) FixedSize() (int, error) {
	return 0, fmt.Errorf("%w: strings do not have a fixed size", types.ErrInvalidType)
}
