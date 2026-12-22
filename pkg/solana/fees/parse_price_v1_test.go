package fees

import (
	"math"
	"testing"

	"github.com/gagliardetto/solana-go"
	"github.com/stretchr/testify/assert"
)

func TestParsePriceFromTransactionV1NoOverflow(t *testing.T) {
	cuLimit := uint32(1_000_000)
	priorityFee := uint64(20_000_000_000_000) // > MaxUint64 / 1_000_000 (would overflow *priorityFee * 1_000_000)
	tx := &solana.Transaction{
		Message: solana.Message{
			TransactionConfig: solana.TransactionConfig{
				ComputeUnitLimit: &cuLimit,
				PriorityFee:      &priorityFee,
			},
		},
	}

	got := parsePriceFromTransactionV1(tx)
	assert.Equal(t, ComputeUnitPrice(priorityFee), got)

	// Extreme fee exceeding uint64 even after dividing by cuLimit should saturate at MaxUint64
	smallLimit := uint32(1)
	hugeFee := uint64(math.MaxUint64)
	txMax := &solana.Transaction{
		Message: solana.Message{
			TransactionConfig: solana.TransactionConfig{
				ComputeUnitLimit: &smallLimit,
				PriorityFee:      &hugeFee,
			},
		},
	}
	assert.Equal(t, ComputeUnitPrice(math.MaxUint64), parsePriceFromTransactionV1(txMax))
}
