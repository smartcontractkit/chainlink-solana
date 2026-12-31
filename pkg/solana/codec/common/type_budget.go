package commoncodec

import (
	"fmt"

	"github.com/smartcontractkit/chainlink-common/pkg/codec/encodings"
	"github.com/smartcontractkit/chainlink-common/pkg/types"
)

const (
	// MaxTypeNestingDepth is the deepest nesting of IDL types that is followed
	// while building a codec.
	MaxTypeNestingDepth = 32

	// MaxTypeStringBytes bounds the combined length of the names of the Go struct
	// types built for one codec to 1Mib
	MaxTypeStringBytes = 1 << 20
)

// TypeBudget limits the work done to turn caller supplied IDL types into Go
// types. The name of a type built by reflect.StructOf spells out the types of all
// its fields, so an IDL that reuses a type expands exponentially with nesting,
// even though it is small and has no cycles. The zero value is ready to use.
type TypeBudget struct {
	depth     int
	typeBytes int
}

// Descend must be called before following a type into its definition. Every
// successful call must be paired with a call to Ascend.
func (b *TypeBudget) Descend() error {
	if b.depth >= MaxTypeNestingDepth {
		return fmt.Errorf("%w: IDL types are nested deeper than %d levels", types.ErrInvalidConfig, MaxTypeNestingDepth)
	}
	b.depth++
	return nil
}

// Ascend reverses a successful Descend.
func (b *TypeBudget) Ascend() {
	b.depth--
}

// ChargeStruct charges the budget for the struct type that
// encodings.NewStructCodec would build from fields. It must be called before
// NewStructCodec, so that an oversized type is never built.
func (b *TypeBudget) ChargeStruct(fields []encodings.NamedTypeCodec) error {
	// reflect names the type "struct { A *T; B *U }"
	size := len("struct {}")
	for _, field := range fields {
		// Field types were already charged, so reading their names is cheap. The
		// extra bytes are for the separators and the pointer NewStructCodec adds.
		size += len(field.Name) + len(field.Codec.GetType().String()) + len("  *;")
		if size > MaxTypeStringBytes-b.typeBytes {
			return fmt.Errorf("%w: IDL types expand to more than %d bytes of Go type names", types.ErrInvalidConfig, MaxTypeStringBytes)
		}
	}
	b.typeBytes += size
	return nil
}
