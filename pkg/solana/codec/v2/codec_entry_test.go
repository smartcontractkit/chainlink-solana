package codecv2

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"testing"

	anchoridl "github.com/gagliardetto/anchor-go/idl"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/codec/encodings/binary"
	commontypes "github.com/smartcontractkit/chainlink-common/pkg/types"
)

//go:embed testutils/data_storage.json
var dataStorageIdl string

//go:embed testutils/testIDL.json
var testIDL string

//go:embed testutils/itemArray1TypeIDL.json
var itemArray1TypeIDL string

//go:embed testutils/eventItemTypeIDL.json
var eventItemTypeIDL string

//go:embed testutils/itemSliceTypeIDL.json
var itemSliceTypeIDL string

//go:embed testutils/itemArray2TypeIDL.json
var itemArray2TypeIDL string

//go:embed testutils/itemIDL.json
var itemIDL string

func TestNewEventArgsEntry(t *testing.T) {
	for _, idlString := range []string{dataStorageIdl, testIDL, itemArray1TypeIDL, eventItemTypeIDL, itemSliceTypeIDL, itemArray2TypeIDL, itemIDL} {
		var idl anchoridl.Idl
		if err := json.Unmarshal([]byte(idlString), &idl); err != nil {
			t.Fatalf("unexpected error: invalid IDL, error: %v", err)
		}
		for i, event := range idl.Events {
			entry, err := NewEventArgsEntry(fmt.Sprintf("test%d", i), EventIDLTypes{
				Event: event,
				Types: idl.Types,
			}, false, nil, binary.LittleEndian())
			require.NoError(t, err)
			require.NotNil(t, entry)
		}
	}
}

func TestNewInstructionArgsEntry(t *testing.T) {
	for _, idlString := range []string{dataStorageIdl, testIDL, itemArray1TypeIDL, eventItemTypeIDL, itemSliceTypeIDL, itemArray2TypeIDL, itemIDL} {
		var idl anchoridl.Idl
		if err := json.Unmarshal([]byte(idlString), &idl); err != nil {
			t.Fatalf("unexpected error: invalid IDL, error: %v", err)
		}
		for i, instruction := range idl.Instructions {
			if len(instruction.Args) > 0 {
				entry, err := NewInstructionArgsEntry(fmt.Sprintf("test%d", i), InstructionArgsIDLTypes{
					Instruction: instruction,
					Types:       idl.Types,
				}, nil, binary.LittleEndian())
				require.NoError(t, err)
				require.NotNil(t, entry)
			}
		}
	}
}

// anchor-go decodes a JSON null type into a typed-nil pointer. Any encounter of null types should be surfaced as an error.
func TestNewEventArgsEntryWrapper_NullTypes(t *testing.T) {
	t.Parallel()

	const eventName = "Ev"
	idlWithTypes := func(types string) string {
		return `{"instructions":[],"events":[{"name":"Ev","discriminator":[1,2,3,4,5,6,7,8]}],"types":[` + types + `]}`
	}
	idlWithField := func(fieldType string) string {
		return idlWithTypes(`{"name":"Ev","type":{"kind":"struct","fields":[{"name":"y","type":` + fieldType + `}]}}`)
	}

	t.Run("valid types are accepted", func(t *testing.T) {
		t.Parallel()
		for _, fieldType := range []string{`"u8"`, `{"option":"u8"}`, `{"vec":"u8"}`, `{"array":["u8",28]}`, `{"array":["u16",28]}`} {
			entry, err := NewEventArgsEntryWrapper(eventName, idlWithField(fieldType), true, nil, binary.LittleEndian())
			require.NoError(t, err, fieldType)
			require.NotNil(t, entry, fieldType)
		}
	})

	tests := []struct {
		name string
		idl  string
	}{
		{"type definition", idlWithTypes(`{"name":"Ev","type":null}`)},
		{"referenced type definition", idlWithTypes(`{"name":"Ev","type":{"kind":"struct","fields":[{"name":"y","type":{"defined":{"name":"Inner"}}}]}},{"name":"Inner","type":null}`)},
		{"field", idlWithField(`null`)},
		{"option element", idlWithField(`{"option":null}`)},
		{"coption element", idlWithField(`{"coption":null}`)},
		{"vec element", idlWithField(`{"vec":null}`)},
		{"array element", idlWithField(`{"array":[null,4]}`)},
		{"array element with length 28", idlWithField(`{"array":[null,28]}`)},
		{"array length", idlWithField(`{"array":["u8",null]}`)},
		{"nested in length 28 array", idlWithField(`{"array":[{"vec":null},28]}`)},
		{"array length nested in length 28 array", idlWithField(`{"array":[{"array":["u8",null]},28]}`)},
		{"nested in coption", idlWithField(`{"coption":{"option":null}}`)},
		{"array length nested in coption", idlWithField(`{"coption":{"array":["u8",null]}}`)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.NotPanics(t, func() {
				_, err := NewEventArgsEntryWrapper(eventName, tc.idl, true, nil, binary.LittleEndian())
				require.ErrorIs(t, err, commontypes.ErrInvalidConfig)
			})
		})
	}
}
