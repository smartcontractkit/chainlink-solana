package codec_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	anchoridl "github.com/gagliardetto/anchor-go/idl"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/codec/encodings/binary"
	"github.com/smartcontractkit/chainlink-common/pkg/types"

	"github.com/smartcontractkit/chainlink-solana/pkg/solana/codec"
	solcommoncodec "github.com/smartcontractkit/chainlink-solana/pkg/solana/codec/common"
	codecv1 "github.com/smartcontractkit/chainlink-solana/pkg/solana/codec/v1"
	codecv2 "github.com/smartcontractkit/chainlink-solana/pkg/solana/codec/v2"
	logpollertypes "github.com/smartcontractkit/chainlink-solana/pkg/solana/logpoller/types"
)

type obj = map[string]any

type testStruct struct {
	name   string
	fields []testField
}

// testField is a u8 if ref is empty, otherwise a reference to the type ref.
type testField struct{ name, ref string }

// fanOut returns types L0..Ln where every Lk holds two fields of type Lk-1, so
// that the expanded type doubles with every level.
func fanOut(n int) []testStruct {
	structs := []testStruct{{name: "L0", fields: []testField{{name: "a"}}}}
	for i := 1; i <= n; i++ {
		prev := fmt.Sprintf("L%d", i-1)
		structs = append(structs, testStruct{name: fmt.Sprintf("L%d", i), fields: []testField{{"a", prev}, {"b", prev}}})
	}
	return structs
}

// chain returns types L0..Ln where every Lk holds one field of type Lk-1.
func chain(n int) []testStruct {
	structs := []testStruct{{name: "L0", fields: []testField{{name: "a"}}}}
	for i := 1; i <= n; i++ {
		structs = append(structs, testStruct{name: fmt.Sprintf("L%d", i), fields: []testField{{"a", fmt.Sprintf("L%d", i-1)}}})
	}
	return structs
}

// testIDL builds an IDL with an event "E" and, in the v2 format, an instruction
// "ix", both holding the given fields.
func testIDL(t *testing.T, isV2 bool, structs []testStruct, root []testField) string {
	fields := func(in []testField) []any {
		out := make([]any, len(in))
		for i, f := range in {
			var typ any = "u8"
			switch {
			case f.ref != "" && isV2:
				typ = obj{"defined": obj{"name": f.ref}}
			case f.ref != "":
				typ = obj{"defined": f.ref}
			}
			out[i] = obj{"name": f.name, "type": typ}
		}
		return out
	}
	var typeDefs []any
	for _, s := range structs {
		typeDefs = append(typeDefs, obj{"name": s.name, "type": obj{"kind": "struct", "fields": fields(s.fields)}})
	}

	var idl obj
	if isV2 {
		discriminator := []int{1, 2, 3, 4, 5, 6, 7, 8}
		typeDefs = append(typeDefs, obj{"name": "E", "type": obj{"kind": "struct", "fields": fields(root)}})
		idl = obj{
			"address":      "11111111111111111111111111111111",
			"metadata":     obj{"name": "test", "version": "0.1.0", "spec": "0.1.0"},
			"instructions": []any{obj{"name": "ix", "discriminator": discriminator, "accounts": []any{}, "args": fields(root)}},
			"events":       []any{obj{"name": "E", "discriminator": discriminator}},
			"types":        typeDefs,
		}
	} else {
		idl = obj{"version": "0.1.0", "name": "test", "events": []any{obj{"name": "E", "fields": fields(root)}}, "types": typeDefs}
	}

	b, err := json.Marshal(idl)
	require.NoError(t, err)
	return string(b)
}

func TestTypeBudget(t *testing.T) {
	t.Parallel()

	builder := binary.LittleEndian()
	builds := map[string]struct {
		isV2  bool
		build func(idl string) error
	}{
		"v1 event": {build: func(idl string) error {
			_, err := codecv1.NewEventArgsEntryWrapper("E", idl, true, nil, builder)
			return err
		}},
		"v2 event": {isV2: true, build: func(idl string) error {
			_, err := codecv2.NewEventArgsEntryWrapper("E", idl, true, nil, builder)
			return err
		}},
		"v2 instruction": {isV2: true, build: func(idl string) error {
			var parsed anchoridl.Idl
			if err := json.Unmarshal([]byte(idl), &parsed); err != nil {
				return err
			}
			_, err := codecv2.CreateCodecEntry(parsed.Instructions[0], "ix", parsed, nil)
			return err
		}},
		// the entry point of the log poller, which tries v2 and then v1
		"log filter": {isV2: true, build: func(idl string) error {
			_, err := codec.NewEventCodecEntry(logpollertypes.Filter{EventName: "E", ContractIdl: idl}, true, nil, builder)
			return err
		}},
	}

	// listing the types bottom up as root fields builds each one from an already
	// built type, so the recursion stays shallow while the types get deep
	bottomUp := make([]testField, 0, 2000)
	for i := range 2000 {
		bottomUp = append(bottomUp, testField{fmt.Sprintf("f%d", i), fmt.Sprintf("L%d", i)})
	}

	cases := []struct {
		name    string
		structs []testStruct
		root    []testField
		errText string
	}{
		{name: "reused types within budget", structs: fanOut(8), root: []testField{{"x", "L8"}}},
		{name: "nesting within limit", structs: chain(solcommoncodec.MaxTypeNestingDepth - 2), root: []testField{{"x", fmt.Sprintf("L%d", solcommoncodec.MaxTypeNestingDepth-2)}}},
		{name: "exponential expansion", structs: fanOut(20), root: []testField{{"x", "L20"}}, errText: "bytes of Go type names"},
		{
			name:    "long field names",
			structs: []testStruct{{name: "L0", fields: []testField{{name: strings.Repeat("a", 64<<10)}}}},
			root: []testField{
				{"a", "L0"}, {"b", "L0"}, {"c", "L0"}, {"d", "L0"}, {"e", "L0"}, {"f", "L0"}, {"g", "L0"}, {"h", "L0"},
				{"i", "L0"}, {"j", "L0"}, {"k", "L0"}, {"l", "L0"}, {"m", "L0"}, {"n", "L0"}, {"o", "L0"}, {"p", "L0"},
			},
			errText: "bytes of Go type names",
		},
		{name: "deep types built bottom up", structs: chain(2000), root: bottomUp, errText: "bytes of Go type names"},
		{name: "too deeply nested", structs: chain(100), root: []testField{{"x", "L100"}}, errText: "nested deeper"},
		{
			// not caught by the circular dependency check, which only sees direct pairs
			name: "three type cycle",
			structs: []testStruct{
				{name: "A", fields: []testField{{"f", "B"}}},
				{name: "B", fields: []testField{{"f", "C"}}},
				{name: "C", fields: []testField{{"f", "A"}}},
			},
			root:    []testField{{"x", "A"}},
			errText: "nested deeper",
		},
	}

	for buildName, b := range builds {
		for _, tc := range cases {
			t.Run(buildName+"/"+tc.name, func(t *testing.T) {
				t.Parallel()

				err := b.build(testIDL(t, b.isV2, tc.structs, tc.root))
				if tc.errText == "" {
					require.NoError(t, err)
					return
				}
				require.ErrorIs(t, err, types.ErrInvalidConfig)
				assert.ErrorContains(t, err, tc.errText)
			})
		}
	}
}
