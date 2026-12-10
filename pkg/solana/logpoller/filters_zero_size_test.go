package logpoller

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/logger"

	solcommoncodec "github.com/smartcontractkit/chainlink-solana/pkg/solana/codec/common"
	"github.com/smartcontractkit/chainlink-solana/pkg/solana/logpoller/mocks"
	"github.com/smartcontractkit/chainlink-solana/pkg/solana/logpoller/types"
)

func zeroSizeArray(inner string, n int) string {
	return fmt.Sprintf(`{"array":[%s,%d]}`, inner, n)
}

// TestFilters_RegisterFilter_RejectsZeroSizeElements covers a caller supplied IDL
// whose array or vector elements occupy no bytes. Decoding those costs CPU per
// element while consuming no input, so nesting them lets a 9 byte event stall the
// single ingestion goroutine. They must be rejected when the filter is registered.
func TestFilters_RegisterFilter_RejectsZeroSizeElements(t *testing.T) {
	maxCount := solcommoncodec.MaxAccountBytes / 4
	empty := zeroSizeArray(`"u8"`, 0)

	fieldTypes := map[string]string{
		"array of empty arrays":   zeroSizeArray(empty, 1),
		"nested max empty arrays": zeroSizeArray(zeroSizeArray(zeroSizeArray(`"u8"`, 0), maxCount), maxCount),
		"triple nested":           zeroSizeArray(zeroSizeArray(zeroSizeArray(empty, maxCount), maxCount), maxCount),
		"vec of empty arrays":     fmt.Sprintf(`{"vec":%s}`, empty),
		"vec of nested empty":     fmt.Sprintf(`{"vec":%s}`, zeroSizeArray(empty, maxCount)),
		"array of vec of empty":   zeroSizeArray(fmt.Sprintf(`{"vec":%s}`, empty), 2),
	}

	for _, idl := range oversizedFieldIDLs {
		for name, fieldType := range fieldTypes {
			t.Run(idl.name+"/"+name, func(t *testing.T) {
				lggr := logger.Sugared(logger.Test(t))
				orm := mocks.NewMockORM(t)
				fs := newFilters(lggr, orm, nil)
				orm.On("SelectFilters", mock.Anything).Return(nil, nil).Once()
				orm.On("SelectSeqNums", mock.Anything).Return(map[int64]int64{}, nil).Once()

				err := fs.RegisterFilter(t.Context(), types.Filter{
					Name:        idl.name,
					ContractIdl: fmt.Sprintf(idl.idl, fieldType),
					EventName:   "TestItem",
					SubkeyPaths: [][]string{{"Field"}},
				})
				require.ErrorContains(t, err, "zero-size")
			})
		}
	}
}

// TestFilters_RegisterFilter_AcceptsEmptyArrayField ensures a lone empty array,
// which decodes no elements, is still accepted.
func TestFilters_RegisterFilter_AcceptsEmptyArrayField(t *testing.T) {
	for _, idl := range oversizedFieldIDLs {
		t.Run(idl.name, func(t *testing.T) {
			lggr := logger.Sugared(logger.Test(t))
			orm := mocks.NewMockORM(t)
			fs := newFilters(lggr, orm, nil)
			orm.On("SelectFilters", mock.Anything).Return(nil, nil).Once()
			orm.On("SelectSeqNums", mock.Anything).Return(map[int64]int64{}, nil).Once()
			orm.On("InsertFilter", mock.Anything, mock.Anything).Return(int64(1), nil).Once()

			require.NoError(t, fs.RegisterFilter(t.Context(), types.Filter{
				Name:        idl.name,
				ContractIdl: fmt.Sprintf(idl.idl, zeroSizeArray(`"u8"`, 0)),
				EventName:   "TestItem",
			}))
		})
	}
}
