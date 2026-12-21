package txm

import (
	"context"
	"crypto/ed25519"
	"math"
	"sync"
	"testing"
	"time"

	solanaGo "github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/programs/system"
	"github.com/gagliardetto/solana-go/rpc"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"

	"github.com/smartcontractkit/chainlink-common/pkg/logger"
	commontypes "github.com/smartcontractkit/chainlink-common/pkg/types"

	"github.com/smartcontractkit/chainlink-solana/pkg/solana/client"
	clientmocks "github.com/smartcontractkit/chainlink-solana/pkg/solana/client/mocks"
	"github.com/smartcontractkit/chainlink-solana/pkg/solana/config"
	"github.com/smartcontractkit/chainlink-solana/pkg/solana/fees"
	ksmocks "github.com/smartcontractkit/chainlink-solana/pkg/solana/txm/mocks"
	txmutils "github.com/smartcontractkit/chainlink-solana/pkg/solana/txm/utils"
	"github.com/smartcontractkit/chainlink-solana/pkg/solana/utils"
)

func newTransferTx(t *testing.T, payer solanaGo.PublicKey) *solanaGo.Transaction {
	t.Helper()
	tx, err := solanaGo.NewTransaction(
		[]solanaGo.Instruction{system.NewTransferInstruction(1, payer, solanaGo.PublicKey{2}).Build()},
		solanaGo.Hash{3},
		solanaGo.TransactionPayer(payer),
	)
	require.NoError(t, err)
	return tx
}

// toV1Tx returns a copy of tx with its message set to the V1 format.
func toV1Tx(tx solanaGo.Transaction) (solanaGo.Transaction, error) {
	v1Tx := utils.DeepCopyTx(tx)
	if _, err := v1Tx.Message.SetVersion(solanaGo.MessageVersionV1); err != nil {
		return solanaGo.Transaction{}, err
	}
	if err := validateV1Tx(v1Tx); err != nil {
		return solanaGo.Transaction{}, err
	}
	return v1Tx, nil
}

func TestToV1Tx(t *testing.T) {
	t.Parallel()
	payer := solanaGo.PublicKey{1}

	t.Run("converts legacy tx without mutating it", func(t *testing.T) {
		tx := newTransferTx(t, payer)
		original := utils.DeepCopyTx(*tx)

		v1Tx, err := toV1Tx(*tx)
		require.NoError(t, err)
		require.Equal(t, solanaGo.MessageVersionV1, v1Tx.Message.GetVersion())
		require.Equal(t, tx.Message.Instructions, v1Tx.Message.Instructions)
		require.Equal(t, original, *tx)
		require.Equal(t, solanaGo.MessageVersionLegacy, tx.Message.GetVersion())
	})

	t.Run("rejects address lookup tables", func(t *testing.T) {
		tx := newTransferTx(t, payer)
		tx.Message.SetAddressTableLookups([]solanaGo.MessageAddressTableLookup{{AccountKey: solanaGo.PublicKey{9}, WritableIndexes: []uint8{0}}})
		_, err := toV1Tx(*tx)
		require.ErrorContains(t, err, "address table lookups")
	})

	t.Run("rejects compute budget instructions", func(t *testing.T) {
		tx := newTransferTx(t, payer)
		require.NoError(t, fees.SetComputeUnitPrice(tx, 10))
		_, err := toV1Tx(*tx)
		require.ErrorContains(t, err, "ComputeBudget instructions are not supported")
	})
}

func TestApplyComputeBudget(t *testing.T) {
	t.Parallel()

	t.Run("legacy tx gets ComputeBudget instructions", func(t *testing.T) {
		tx := newTransferTx(t, solanaGo.PublicKey{1})
		originalIxs := len(tx.Message.Instructions)
		require.NoError(t, applyComputeBudget(tx, 100_000, 1_000))
		require.Greater(t, len(tx.Message.Instructions), originalIxs)
		require.Nil(t, tx.Message.TransactionConfig.ComputeUnitLimit)
		require.Nil(t, tx.Message.TransactionConfig.PriorityFee)
	})

	t.Run("v1 tx gets inline TransactionConfig", func(t *testing.T) {
		tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
		require.NoError(t, err)
		originalIxs := tx.Message.Instructions
		require.NoError(t, applyComputeBudget(&tx, 100_000, 1_000))
		require.Equal(t, originalIxs, tx.Message.Instructions)
		require.Equal(t, uint32(100_000), *tx.Message.TransactionConfig.ComputeUnitLimit)
		require.Equal(t, uint64(100), *tx.Message.TransactionConfig.PriorityFee)
		require.Equal(t, uint32(MaxLoadedAccountsDataSizeLimit), *tx.Message.TransactionConfig.LoadedAccountsDataSizeLimit)
	})
}

func TestApplyComputeBudget_ClampsLimit(t *testing.T) {
	t.Parallel()

	t.Run("v1 tx clamps limit and derives fee from clamped limit", func(t *testing.T) {
		tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
		require.NoError(t, err)
		require.NoError(t, applyComputeBudget(&tx, math.MaxUint32, 1_000))
		require.Equal(t, uint32(MaxComputeUnitLimit), *tx.Message.TransactionConfig.ComputeUnitLimit)
		require.Equal(t, uint64(1_400), *tx.Message.TransactionConfig.PriorityFee)
	})
}

func TestApplyComputeBudget_V1ZeroLimit(t *testing.T) {
	t.Parallel()

	t.Run("keeps caller limit and derives fee from it", func(t *testing.T) {
		tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
		require.NoError(t, err)
		tx.Message.TransactionConfig = tx.Message.TransactionConfig.WithComputeUnitLimit(50_000).WithPriorityFee(999)
		require.NoError(t, applyComputeBudget(&tx, 0, 1_000_000))
		require.Equal(t, uint32(50_000), *tx.Message.TransactionConfig.ComputeUnitLimit)
		require.Equal(t, uint64(50_000), *tx.Message.TransactionConfig.PriorityFee, "priority fee is always overwritten")
	})

	t.Run("treats caller limit of zero as unset", func(t *testing.T) {
		tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
		require.NoError(t, err)
		tx.Message.TransactionConfig = tx.Message.TransactionConfig.WithComputeUnitLimit(0)
		require.NoError(t, applyComputeBudget(&tx, 0, 1_000))
		require.Equal(t, uint32(DefaultInstructionComputeUnitLimit), *tx.Message.TransactionConfig.ComputeUnitLimit)
	})
}

func TestPrepareTxForSimulation(t *testing.T) {
	t.Parallel()

	t.Run("v1 sets max CU and data-size limits", func(t *testing.T) {
		tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
		require.NoError(t, err)
		require.NoError(t, prepareTxForSimulation(&tx))
		require.Equal(t, uint32(MaxComputeUnitLimit), *tx.Message.TransactionConfig.ComputeUnitLimit)
		require.Equal(t, uint32(MaxLoadedAccountsDataSizeLimit), *tx.Message.TransactionConfig.LoadedAccountsDataSizeLimit)
	})

	t.Run("v1 preserves an existing data-size limit", func(t *testing.T) {
		tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
		require.NoError(t, err)
		tx.Message.TransactionConfig = tx.Message.TransactionConfig.WithLoadedAccountsDataSizeLimit(1_000_000)
		require.NoError(t, prepareTxForSimulation(&tx))
		require.Equal(t, uint32(MaxComputeUnitLimit), *tx.Message.TransactionConfig.ComputeUnitLimit)
		require.Equal(t, uint32(1_000_000), *tx.Message.TransactionConfig.LoadedAccountsDataSizeLimit)
	})
}

func TestV1PriorityFee(t *testing.T) {
	t.Parallel()
	require.Equal(t, uint64(0), v1PriorityFee(0, 200_000))
	require.Equal(t, uint64(1), v1PriorityFee(1, 200_000))                                       // 0.2 lamports rounds up
	require.Equal(t, uint64(200), v1PriorityFee(1_000, 200_000))                                 // exact
	require.Equal(t, uint64(201), v1PriorityFee(1_001, 200_000))                                 // 200.2 rounds up
	require.Equal(t, uint64(math.MaxUint64), v1PriorityFee(math.MaxUint64, MaxComputeUnitLimit)) // saturates
}

func TestTxm_BuildTx_V1(t *testing.T) {
	t.Parallel()

	ks := ksmocks.NewSimpleKeystore(t)
	ks.On("Sign", mock.Anything, mock.Anything, mock.Anything).Return(make([]byte, 64), nil)
	loader := utils.NewStaticLoader[client.ReaderWriter](clientmocks.NewReaderWriter(t))
	txm, err := NewTxm("buildtx_v1_test", loader, nil, config.NewDefault(), ks, logger.Test(t))
	require.NoError(t, err)

	v1Tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
	require.NoError(t, err)
	v1Tx.Message.TransactionConfig = v1Tx.Message.TransactionConfig.WithHeapSize(64 * 1024)
	original := utils.DeepCopyTx(v1Tx)

	cfg := txmutils.TxConfig{ComputeUnitLimit: 100_000, BaseComputeUnitPrice: 1_000, ComputeUnitPriceMin: 0, ComputeUnitPriceMax: 1_000_000}
	msg := pendingTx{tx: v1Tx, cfg: cfg}

	built, err := txm.buildTx(t.Context(), msg, 0)
	require.NoError(t, err)
	require.Equal(t, original, msg.tx, "buildTx mutated the caller's transaction")
	require.Equal(t, solanaGo.MessageVersionV1, built.Message.GetVersion())
	require.Equal(t, v1Tx.Message.Instructions, built.Message.Instructions, "no ComputeBudget instructions should be added")
	require.Equal(t, v1Tx.Message.AccountKeys, built.Message.AccountKeys)
	require.Len(t, built.Signatures, 1)

	txCfg := built.Message.TransactionConfig
	require.NotNil(t, txCfg.ComputeUnitLimit)
	require.Equal(t, uint32(100_000), *txCfg.ComputeUnitLimit)
	require.NotNil(t, txCfg.PriorityFee)
	require.Equal(t, uint64(100), *txCfg.PriorityFee)
	require.NotNil(t, txCfg.HeapSize, "caller provided config values should be preserved")
	require.Equal(t, uint32(64*1024), *txCfg.HeapSize)
	require.NotNil(t, txCfg.LoadedAccountsDataSizeLimit)
	require.Equal(t, uint32(MaxLoadedAccountsDataSizeLimit), *txCfg.LoadedAccountsDataSizeLimit)

	wire, err := built.MarshalBinary()
	require.NoError(t, err)
	require.Equal(t, byte(0x81), wire[0])

	t.Run("fee bump increases priority fee", func(t *testing.T) {
		bumped, err := txm.buildTx(t.Context(), msg, 1)
		require.NoError(t, err)
		require.Greater(t, *bumped.Message.TransactionConfig.PriorityFee, *txCfg.PriorityFee)
		require.Equal(t, *txCfg.ComputeUnitLimit, *bumped.Message.TransactionConfig.ComputeUnitLimit)
	})

	t.Run("falls back to default compute unit limit", func(t *testing.T) {
		noLimit := msg
		noLimit.cfg.ComputeUnitLimit = 0
		built, err := txm.buildTx(t.Context(), noLimit, 0)
		require.NoError(t, err)
		require.Equal(t, uint32(DefaultInstructionComputeUnitLimit), *built.Message.TransactionConfig.ComputeUnitLimit)
		require.Equal(t, uint64(200), *built.Message.TransactionConfig.PriorityFee)
	})

	t.Run("zero configured limit preserves caller-provided limit", func(t *testing.T) {
		inline := msg
		inline.tx = utils.DeepCopyTx(v1Tx)
		inline.tx.Message.TransactionConfig = inline.tx.Message.TransactionConfig.WithComputeUnitLimit(MaxComputeUnitLimit)
		inline.cfg.ComputeUnitLimit = 0
		for retry := 0; retry < 2; retry++ {
			built, err := txm.buildTx(t.Context(), inline, retry)
			require.NoError(t, err)
			require.Equal(t, uint32(MaxComputeUnitLimit), *built.Message.TransactionConfig.ComputeUnitLimit)
		}
	})

	t.Run("non-zero configured limit overrides caller-provided limit", func(t *testing.T) {
		inline := msg
		inline.tx = utils.DeepCopyTx(v1Tx)
		inline.tx.Message.TransactionConfig = inline.tx.Message.TransactionConfig.WithComputeUnitLimit(MaxComputeUnitLimit)
		built, err := txm.buildTx(t.Context(), inline, 0)
		require.NoError(t, err)
		require.Equal(t, uint32(100_000), *built.Message.TransactionConfig.ComputeUnitLimit)
	})
}

func TestTxm_EstimateComputeUnitLimit_V1(t *testing.T) {
	t.Parallel()

	ks := ksmocks.NewSimpleKeystore(t)
	ks.On("Sign", mock.Anything, mock.Anything, mock.Anything).Return(make([]byte, 64), nil)
	mc := clientmocks.NewReaderWriter(t)
	txm, err := NewTxm("estimate_v1_test", utils.NewStaticLoader[client.ReaderWriter](mc), nil, config.NewDefault(), ks, logger.Test(t))
	require.NoError(t, err)

	v1Tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
	require.NoError(t, err)

	used := uint64(1_000)
	mc.On("SimulateTx", mock.Anything, mock.IsType(&solanaGo.Transaction{}), mock.Anything).Run(func(args mock.Arguments) {
		simTx := args.Get(1).(*solanaGo.Transaction)
		assert.Equal(t, solanaGo.MessageVersionV1, simTx.Message.GetVersion())
		assert.Equal(t, v1Tx.Message.Instructions, simTx.Message.Instructions)
		if assert.NotNil(t, simTx.Message.TransactionConfig.ComputeUnitLimit) {
			assert.Equal(t, uint32(MaxComputeUnitLimit), *simTx.Message.TransactionConfig.ComputeUnitLimit)
		}
		if assert.NotNil(t, simTx.Message.TransactionConfig.LoadedAccountsDataSizeLimit) {
			assert.Equal(t, uint32(MaxLoadedAccountsDataSizeLimit), *simTx.Message.TransactionConfig.LoadedAccountsDataSizeLimit)
		}
	}).Return(&rpc.SimulateTransactionResult{UnitsConsumed: &used}, nil).Once()

	limit, err := txm.EstimateComputeUnitLimit(t.Context(), &v1Tx, "")
	require.NoError(t, err)
	require.Equal(t, uint32(1_100), limit)
	require.Nil(t, v1Tx.Message.TransactionConfig.ComputeUnitLimit, "estimation must not mutate the tx")
}

func TestTxm_Enqueue_V1(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	ks := ksmocks.NewSimpleKeystore(t)
	ks.On("Sign", mock.Anything, mock.Anything, mock.Anything).Return(make([]byte, 64), nil)
	mc := clientmocks.NewReaderWriter(t)
	mc.On("SignatureStatuses", mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	mc.On("GetLatestBlockHeight", mock.Anything).Return(uint64(1), nil).Maybe()
	mc.On("SimulateTx", mock.Anything, mock.Anything, mock.Anything).Return(&rpc.SimulateTransactionResult{}, nil).Maybe()

	cfg := config.NewDefault()
	txm, err := NewTxm("enqueue_v1_test", utils.NewStaticLoader[client.ReaderWriter](mc), nil, cfg, ks, logger.Test(t))
	require.NoError(t, err)

	v1Tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
	require.NoError(t, err)
	require.ErrorContains(t, txm.Enqueue(ctx, "", &v1Tx, nil, 100), "not started")

	require.NoError(t, txm.Start(ctx))
	t.Cleanup(func() { require.NoError(t, txm.Close()) })

	t.Run("sends v1 tx", func(t *testing.T) {
		tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
		require.NoError(t, err)
		original := utils.DeepCopyTx(tx)

		var once sync.Once
		sent := make(chan solanaGo.Transaction, 1)
		mc.On("SendTx", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
			once.Do(func() { sent <- *args.Get(1).(*solanaGo.Transaction) })
		}).Return(solanaGo.Signature{4}, nil)

		txID := uuid.NewString()
		require.NoError(t, txm.Enqueue(ctx, "", &tx, &txID, 100))
		require.Equal(t, original, tx, "Enqueue must not mutate the caller's tx")

		select {
		case sentTx := <-sent:
			require.Equal(t, solanaGo.MessageVersionV1, sentTx.Message.GetVersion())
			require.Equal(t, tx.Message.Instructions, sentTx.Message.Instructions)
			require.NotNil(t, sentTx.Message.TransactionConfig.ComputeUnitLimit)
			require.Equal(t, cfg.ComputeUnitLimitDefault(), *sentTx.Message.TransactionConfig.ComputeUnitLimit)
			require.NotNil(t, sentTx.Message.TransactionConfig.PriorityFee)
			require.NotNil(t, sentTx.Message.TransactionConfig.LoadedAccountsDataSizeLimit)
			_, err2 := sentTx.MarshalBinary()
			require.NoError(t, err2)
		case <-time.After(5 * time.Second):
			t.Fatal("tx was not sent")
		}

		status, err := txm.GetTransactionStatus(ctx, txID)
		require.NoError(t, err)
		require.Equal(t, commontypes.Pending, status)
	})

	t.Run("rejects oversized tx without storing it", func(t *testing.T) {
		payer := solanaGo.PublicKey{1}
		for _, v1 := range []bool{false, true} {
			ix := solanaGo.NewInstruction(solanaGo.PublicKey{7}, solanaGo.AccountMetaSlice{solanaGo.Meta(payer).WRITE().SIGNER()}, make([]byte, 5000))
			tx, err := solanaGo.NewTransaction([]solanaGo.Instruction{ix}, solanaGo.Hash{3}, solanaGo.TransactionPayer(payer))
			require.NoError(t, err)
			if v1 {
				v1Tx, convErr := toV1Tx(*tx)
				require.NoError(t, convErr)
				tx = &v1Tx
			}
			txID := uuid.NewString()
			require.ErrorContains(t, txm.Enqueue(ctx, "", tx, &txID, 100), "exceeds limit")
			_, exists := txm.txs.GetTxState(txID)
			require.False(t, exists)
		}
	})

	t.Run("rejects invalid v1 tx", func(t *testing.T) {
		require.ErrorContains(t, txm.Enqueue(ctx, "", nil, nil, 100), "tx is nil pointer")

		tx, err := toV1Tx(*newTransferTx(t, solanaGo.PublicKey{1}))
		require.NoError(t, err)
		require.NoError(t, fees.SetComputeUnitLimit(&tx, 1_000))
		require.ErrorContains(t, txm.Enqueue(ctx, "", &tx, nil, 100), "ComputeBudget instructions are not supported")
	})
}

func TestValidateTxSize(t *testing.T) {
	t.Parallel()
	payer := solanaGo.PublicKey{1}

	newDataTx := func(t *testing.T, v1 bool, dataLen int) solanaGo.Transaction {
		t.Helper()
		ix := solanaGo.NewInstruction(solanaGo.PublicKey{7}, solanaGo.AccountMetaSlice{solanaGo.Meta(payer).WRITE().SIGNER()}, make([]byte, dataLen))
		tx, err := solanaGo.NewTransaction([]solanaGo.Instruction{ix}, solanaGo.Hash{3}, solanaGo.TransactionPayer(payer))
		require.NoError(t, err)
		if v1 {
			v1Tx, err := toV1Tx(*tx)
			require.NoError(t, err)
			return v1Tx
		}
		return *tx
	}

	for _, tc := range []struct {
		name  string
		v1    bool
		limit int
	}{
		{"legacy", false, maxTxSizeLegacy},
		{"v1", true, maxTxSizeV1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// find the largest payload that is accepted
			maxLen := 0
			for n := 0; n <= tc.limit; n++ {
				if validateTxSize(newDataTx(t, tc.v1, n)) != nil {
					break
				}
				maxLen = n
			}
			require.Positive(t, maxLen)
			require.NoError(t, validateTxSize(newDataTx(t, tc.v1, maxLen)))
			require.ErrorContains(t, validateTxSize(newDataTx(t, tc.v1, maxLen+1)), "exceeds limit")

			// the accepted tx must land exactly on the limit once built the way buildTx does
			built := utils.DeepCopyTx(newDataTx(t, tc.v1, maxLen))
			require.NoError(t, applyComputeBudget(&built, MaxComputeUnitLimit, 1))
			built.Signatures = append(built.Signatures, solanaGo.Signature{})
			raw, err := built.MarshalBinary()
			require.NoError(t, err)
			require.Len(t, raw, tc.limit)
		})
	}
}

// V1 priority fees are rounded up to whole lamports, so several consecutive bumped prices can produce an
// identical signed tx. retryTx must not allocate a signature slot for those (it would never be set and
// AddSignature would fail with ErrSigAlreadyExists), and later bumps must still produce new signatures.
func TestTxm_RetryTx_V1UnchangedPriorityFee(t *testing.T) {
	t.Parallel()

	_, priv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	payer := solanaGo.PublicKeyFromBytes(priv[32:])

	ks := ksmocks.NewSimpleKeystore(t)
	ks.On("Sign", mock.Anything, mock.Anything, mock.Anything).Return(
		func(_ context.Context, _ string, data []byte) []byte { return ed25519.Sign(priv, data) },
		func(_ context.Context, _ string, _ []byte) error { return nil })

	var mu sync.Mutex
	sent := map[solanaGo.Signature]int{}
	rw := clientmocks.NewReaderWriter(t)
	rw.On("SendTx", mock.Anything, mock.Anything).Return(
		func(_ context.Context, tx *solanaGo.Transaction) solanaGo.Signature {
			mu.Lock()
			defer mu.Unlock()
			sent[tx.Signatures[0]]++
			return tx.Signatures[0]
		}, nil)

	lggr, observer := logger.TestObserved(t, zapcore.DebugLevel)
	txm, err := NewTxm("v1_unchanged_fee", utils.NewStaticLoader[client.ReaderWriter](rw), nil, config.NewDefault(), ks, lggr)
	require.NoError(t, err)

	v1Tx, err := toV1Tx(*newTransferTx(t, payer))
	require.NoError(t, err)
	msg := pendingTx{id: uuid.NewString(), tx: v1Tx, cfg: txmutils.TxConfig{
		ComputeUnitLimit:     200_000,
		BaseComputeUnitPrice: 1,
		ComputeUnitPriceMax:  1_000_000,
		FeeBumpPeriod:        20 * time.Millisecond,
		Timeout:              time.Second,
	}}

	// the first bumps must not change the effective fee, otherwise this test proves nothing
	first, err := txm.buildTx(t.Context(), msg, 0)
	require.NoError(t, err)
	second, err := txm.buildTx(t.Context(), msg, 1)
	require.NoError(t, err)
	require.Equal(t, first.Signatures[0], second.Signatures[0])

	require.NoError(t, txm.txs.New(msg))
	_, _, _, err = txm.sendWithRetry(t.Context(), msg)
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(sent) >= 2 // a later bump advanced past the collapsed fees
	}, 5*time.Second, 10*time.Millisecond)
	txm.done.Wait()

	assert.Zero(t, observer.FilterMessageSnippet("error in adding retry transaction").Len(), "duplicate signature must not reach AddSignature")
	assert.Zero(t, observer.FilterLevelExact(zapcore.ErrorLevel).Len())
	assert.Zero(t, observer.FilterMessageSnippet("original signature does not match").Len())
}
