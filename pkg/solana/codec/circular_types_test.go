package codec_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/codec/encodings/binary"

	"github.com/smartcontractkit/chainlink-solana/pkg/solana/codec"
	"github.com/smartcontractkit/chainlink-solana/pkg/solana/logpoller/types"
)

// Type references in a contract IDL are caller supplied on the log poller path. A cycle that is not
// detected could recurse until the stack overflows.
func TestNewEventCodecEntry_TypeReferences(t *testing.T) {
	t.Parallel()

	// each type is described as a name followed by the names of the types its fields refer to
	type typeRefs []string

	const circular = "circular dependency detected"
	tests := []struct {
		name     string
		types    []typeRefs // the first type is the event
		circular bool
	}{
		{"self reference", []typeRefs{{"Ev", "A"}, {"A", "A"}}, true},
		{"two type cycle", []typeRefs{{"Ev", "A"}, {"A", "B"}, {"B", "A"}}, true},
		{"three type cycle", []typeRefs{{"Ev", "A"}, {"A", "B"}, {"B", "C"}, {"C", "A"}}, true},
		{"five type cycle", []typeRefs{{"Ev", "A"}, {"A", "B"}, {"B", "C"}, {"C", "D"}, {"D", "E"}, {"E", "A"}}, true},
		{"cycle after a valid reference", []typeRefs{{"Ev", "Z", "A"}, {"Z"}, {"A", "Z", "B"}, {"B", "C"}, {"C", "A"}}, true},
		{"chain", []typeRefs{{"Ev", "A"}, {"A", "B"}, {"B", "C"}, {"C"}}, false},
		{"shared type", []typeRefs{{"Ev", "A", "B", "C"}, {"A", "C"}, {"B", "C"}, {"C"}}, false},
	}

	formats := []struct {
		name string
		idl  func(defs []typeRefs, wrap string) string
	}{
		{"v1", func(defs []typeRefs, wrap string) string {
			fields := func(def typeRefs, suffix string) string {
				out := []string{`{"name":"value","type":"u8"` + suffix + `}`}
				for i, ref := range def[1:] {
					out = append(out, fmt.Sprintf(`{"name":"f%d","type":%s%s}`, i, fmt.Sprintf(wrap, `{"defined":"`+ref+`"}`), suffix))
				}
				return strings.Join(out, ",")
			}
			var typeDefs []string
			for _, def := range defs[1:] {
				typeDefs = append(typeDefs, `{"name":"`+def[0]+`","type":{"kind":"struct","fields":[`+fields(def, "")+`]}}`)
			}
			return `{"version":"0.1.0","name":"test","instructions":[],"events":[{"name":"Ev","fields":[` +
				fields(defs[0], `,"index":false`) + `]}],"types":[` + strings.Join(typeDefs, ",") + `]}`
		}},
		{"v2", func(defs []typeRefs, wrap string) string {
			var typeDefs []string
			for _, def := range defs {
				fields := []string{`{"name":"value","type":"u8"}`}
				for i, ref := range def[1:] {
					fields = append(fields, fmt.Sprintf(`{"name":"f%d","type":%s}`, i, fmt.Sprintf(wrap, `{"defined":{"name":"`+ref+`"}}`)))
				}
				typeDefs = append(typeDefs, `{"name":"`+def[0]+`","type":{"kind":"struct","fields":[`+strings.Join(fields, ",")+`]}}`)
			}
			return `{"instructions":[],"events":[{"name":"Ev","discriminator":[1,2,3,4,5,6,7,8]}],"types":[` + strings.Join(typeDefs, ",") + `]}`
		}},
	}

	for _, format := range formats {
		for _, wrap := range []string{`%s`, `{"option":%s}`, `{"vec":%s}`, `{"array":[%s,2]}`} {
			for _, tc := range tests {
				t.Run(format.name+"/"+wrap+"/"+tc.name, func(t *testing.T) {
					t.Parallel()
					filter := types.Filter{EventName: "Ev", ContractIdl: format.idl(tc.types, wrap)}
					_, err := codec.NewEventCodecEntry(filter, true, nil, binary.LittleEndian())
					if tc.circular {
						require.ErrorContains(t, err, format.name+" err: ")
						require.ErrorContains(t, err, circular)
						return
					}
					require.NoError(t, err)
				})
			}
		}
	}

	t.Run("v2/cycle through the event type", func(t *testing.T) {
		t.Parallel()
		idl := formats[1].idl([]typeRefs{{"Ev", "A"}, {"A", "B"}, {"B", "Ev"}}, `%s`)
		_, err := codec.NewEventCodecEntry(types.Filter{EventName: "Ev", ContractIdl: idl}, true, nil, binary.LittleEndian())
		require.ErrorContains(t, err, circular)
	})
}
