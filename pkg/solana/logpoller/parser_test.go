package logpoller

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/gagliardetto/solana-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/types/query"
	"github.com/smartcontractkit/chainlink-common/pkg/types/query/primitives"
	solprimitives "github.com/smartcontractkit/chainlink-common/pkg/types/query/primitives/solana"

	"github.com/smartcontractkit/chainlink-solana/pkg/solana/logpoller/types"
)

var (
	chainID = "chain"
	txHash  = "4VJEi7D9ia2R4L6xgPE7bKTtNAtJ2KGHTtq1VEztEMtpcevGPzGpyvnm6EgkMCPhSQTAQ9XwdyqVYzqbf35zJyF"
)

func assertArgs(t *testing.T, args *queryArgs, numVals int) {
	values, err := args.toArgs()

	assert.Len(t, values, numVals)
	assert.NoError(t, err)
}

func TestDSLParser(t *testing.T) {
	t.Parallel()

	t.Run("query with no filters no order and no limit", func(t *testing.T) {
		t.Parallel()

		parser := &pgDSLParser{}
		expressions := []query.Expression{}
		limiter := query.LimitAndSort{}

		result, args, err := parser.buildQuery(chainID, expressions, limiter)

		require.NoError(t, err)
		assert.Equal(t, logsQuery(" WHERE chain_id = :chain_id ORDER BY "+defaultSort), result)

		assertArgs(t, args, 1)
	})

	t.Run("query with cursor and no order by", func(t *testing.T) {
		t.Parallel()

		var pk solana.PublicKey

		_, _ = rand.Read(pk[:])

		subkey, err := NewEventBySubKeyFilter(0, []primitives.ValueComparator{
			{Value: 42, Operator: primitives.Gte},
			{Value: "test_value", Operator: primitives.Eq},
		})

		require.NoError(t, err)

		parser := &pgDSLParser{}
		expressions := []query.Expression{
			NewAddressFilter(pk),
			NewEventSigFilter(types.NewEventSignatureFromName("TestEvent")),
			subkey,
			query.Confidence(primitives.Unconfirmed),
		}
		limiter := query.NewLimitAndSort(query.CursorLimit(fmt.Sprintf("10-5-%s", txHash), query.CursorFollowing, 20))

		result, args, err := parser.buildQuery(chainID, expressions, limiter)
		expected := logsQuery(
			" WHERE chain_id = :chain_id " +
				"AND (address = :address_0 AND event_sig = :event_sig_0 AND subkey_values[:subkey_index_0] >= :subkey_value_0 " +
				"AND subkey_values[:subkey_index_0] = :subkey_value_1) " +
				"AND (block_number > :cursor_block_number OR (block_number = :cursor_block_number " +
				"AND log_index > :cursor_log_index)) " +
				"ORDER BY block_number ASC, log_index ASC, tx_hash ASC LIMIT 20")

		require.NoError(t, err)
		assert.Equal(t, expected, result)

		assertArgs(t, args, 8)
	})

	t.Run("query scoped to filter name", func(t *testing.T) {
		t.Parallel()

		var pk solana.PublicKey

		_, _ = rand.Read(pk[:])

		parser := &pgDSLParser{}
		expressions := []query.Expression{
			NewAddressFilter(pk),
			solprimitives.NewFilterNameFilter("trigger-1-solana-log-trigger"),
		}

		result, args, err := parser.buildQuery(chainID, expressions, query.LimitAndSort{})
		expected := logsQuery(
			" WHERE chain_id = :chain_id " +
				"AND (address = :address_0 AND filter_id = (SELECT id FROM solana.log_poller_filters " +
				"WHERE chain_id = :chain_id AND name = :filter_name_0 AND NOT is_deleted)) " +
				"ORDER BY " + defaultSort)

		require.NoError(t, err)
		assert.Equal(t, expected, result)

		assertArgs(t, args, 3)
	})

	t.Run("query with limit and no order by", func(t *testing.T) {
		t.Parallel()

		var pk solana.PublicKey

		_, _ = rand.Read(pk[:])

		subkey, err := NewEventBySubKeyFilter(0, []primitives.ValueComparator{
			{Value: 42, Operator: primitives.Gte},
			{Value: "test_value", Operator: primitives.Eq},
		})

		require.NoError(t, err)

		parser := &pgDSLParser{}
		expressions := []query.Expression{
			NewAddressFilter(pk),
			NewEventSigFilter(types.NewEventSignatureFromName("TestEvent")),
			subkey,
		}
		limiter := query.NewLimitAndSort(query.CountLimit(20))

		result, args, err := parser.buildQuery(chainID, expressions, limiter)
		expected := logsQuery(
			" WHERE chain_id = :chain_id " +
				"AND (address = :address_0 AND event_sig = :event_sig_0 " +
				"AND subkey_values[:subkey_index_0] >= :subkey_value_0 AND subkey_values[:subkey_index_0] = :subkey_value_1) " +
				"ORDER BY " + defaultSort + " " +
				"LIMIT 20")

		require.NoError(t, err)
		assert.Equal(t, expected, result)

		assertArgs(t, args, 6)
	})

	t.Run("query with order by sequence no cursor no limit", func(t *testing.T) {
		t.Parallel()

		parser := &pgDSLParser{}
		expressions := []query.Expression{}
		limiter := query.NewLimitAndSort(query.Limit{}, query.NewSortBySequence(query.Desc))

		result, args, err := parser.buildQuery(chainID, expressions, limiter)
		expected := logsQuery(
			" WHERE chain_id = :chain_id " +
				"ORDER BY block_number DESC, log_index DESC, tx_hash DESC")

		require.NoError(t, err)
		assert.Equal(t, expected, result)

		assertArgs(t, args, 1)
	})

	t.Run("query with multiple order by no limit", func(t *testing.T) {
		t.Parallel()

		parser := &pgDSLParser{}
		expressions := []query.Expression{}
		limiter := query.NewLimitAndSort(query.Limit{}, query.NewSortByBlock(query.Asc), query.NewSortByTimestamp(query.Desc))

		result, args, err := parser.buildQuery(chainID, expressions, limiter)
		expected := logsQuery(
			" WHERE chain_id = :chain_id " +
				"ORDER BY block_number ASC, block_timestamp DESC")

		require.NoError(t, err)
		assert.Equal(t, expected, result)

		assertArgs(t, args, 1)
	})

	t.Run("basic query with default primitives no order by and cursor", func(t *testing.T) {
		t.Parallel()

		parser := &pgDSLParser{}
		expressions := []query.Expression{
			query.Timestamp(10, primitives.Eq),
			query.TxHash(txHash),
			query.Block("99", primitives.Neq),
			query.Confidence(primitives.Finalized),
		}
		limiter := query.NewLimitAndSort(query.CursorLimit(fmt.Sprintf("10-20-%s", txHash), query.CursorPrevious, 20))

		result, args, err := parser.buildQuery(chainID, expressions, limiter)
		expected := logsQuery(
			" WHERE chain_id = :chain_id " +
				"AND (block_timestamp = :block_timestamp_0 AND tx_hash = :tx_hash_0 " +
				"AND block_number != :block_number_0) " +
				"AND (block_number < :cursor_block_number OR (block_number = :cursor_block_number " +
				"AND log_index < :cursor_log_index)) " +
				"ORDER BY block_number DESC, log_index DESC, tx_hash DESC LIMIT 20")

		require.NoError(t, err)
		assert.Equal(t, expected, result)

		assertArgs(t, args, 6)
	})

	t.Run("query for finality", func(t *testing.T) {
		t.Parallel()

		t.Run("finalized", func(t *testing.T) {
			parser := &pgDSLParser{}
			expressions := []query.Expression{query.Confidence(primitives.Finalized)}
			limiter := query.LimitAndSort{}

			result, args, err := parser.buildQuery(chainID, expressions, limiter)
			expected := logsQuery(
				" WHERE chain_id = :chain_id " +
					"ORDER BY " + defaultSort)

			require.NoError(t, err)
			assert.Equal(t, expected, result)

			assertArgs(t, args, 1)
		})

		t.Run("unconfirmed", func(t *testing.T) {
			parser := &pgDSLParser{}
			expressions := []query.Expression{query.Confidence(primitives.Unconfirmed)}
			limiter := query.LimitAndSort{}

			result, args, err := parser.buildQuery(chainID, expressions, limiter)
			expected := logsQuery(
				" WHERE chain_id = :chain_id " +
					"ORDER BY " + defaultSort)

			require.NoError(t, err)
			assert.Equal(t, expected, result)

			assertArgs(t, args, 1)
		})
	})

	t.Run("query for event topic", func(t *testing.T) {
		t.Parallel()

		subKeyFilter, err := NewEventBySubKeyFilter(2, []primitives.ValueComparator{
			{Value: 4, Operator: primitives.Gt},
			{Value: 7, Operator: primitives.Lt},
		})
		require.NoError(t, err)

		parser := &pgDSLParser{}
		expressions := []query.Expression{subKeyFilter}
		limiter := query.LimitAndSort{}

		result, args, err := parser.buildQuery(chainID, expressions, limiter)
		require.NoError(t, err)
		expectedQuery := logsQuery(
			" WHERE chain_id = :chain_id " +
				"AND subkey_values[:subkey_index_0] > :subkey_value_0 AND subkey_values[:subkey_index_0] < :subkey_value_1 ORDER BY " + defaultSort)

		var iValLower, iValUpper types.IndexedValue
		iValLower, err = types.NewIndexedValue(4)
		require.NoError(t, err)
		iValUpper, err = types.NewIndexedValue(7)
		require.NoError(t, err)

		expectedArgs := map[string]any{
			"chain_id":       chainID,
			"subkey_index_0": uint64(3),
			"subkey_value_0": iValLower,
			"subkey_value_1": iValUpper,
		}

		require.NoError(t, err)
		assert.Equal(t, expectedQuery, result)

		var m map[string]any
		m, err = args.toArgs()
		require.NoError(t, err)
		assert.Equal(t, expectedArgs, m)
	})

	// nested query -> a & (b || c)
	t.Run("nested query", func(t *testing.T) {
		t.Parallel()

		parser := &pgDSLParser{}

		expressions := []query.Expression{
			{BoolExpression: query.BoolExpression{
				Expressions: []query.Expression{
					query.Timestamp(10, primitives.Gte),
					{BoolExpression: query.BoolExpression{
						Expressions: []query.Expression{
							query.TxHash(txHash),
							query.Confidence(primitives.Unconfirmed),
						},
						BoolOperator: query.OR,
					}},
				},
				BoolOperator: query.AND,
			}},
		}
		limiter := query.LimitAndSort{}

		result, args, err := parser.buildQuery(chainID, expressions, limiter)
		expected := logsQuery(
			" WHERE chain_id = :chain_id " +
				"AND (block_timestamp >= :block_timestamp_0 AND tx_hash = :tx_hash_0) " +
				"ORDER BY " + defaultSort)

		require.NoError(t, err)
		assert.Equal(t, expected, result)

		assertArgs(t, args, 3)
	})

	// deep nested query -> a & (b || (c & d))
	t.Run("nested query deep", func(t *testing.T) {
		t.Parallel()

		parser := &pgDSLParser{}
		sigFilter := NewEventSigFilter(types.NewEventSignatureFromName("TestEvent"))

		limiter := query.LimitAndSort{}
		expressions := []query.Expression{
			{BoolExpression: query.BoolExpression{
				Expressions: []query.Expression{
					query.Timestamp(10, primitives.Eq),
					{BoolExpression: query.BoolExpression{
						Expressions: []query.Expression{
							query.TxHash(txHash),
							{BoolExpression: query.BoolExpression{
								Expressions: []query.Expression{
									query.Confidence(primitives.Unconfirmed),
									sigFilter,
								},
								BoolOperator: query.AND,
							}},
						},
						BoolOperator: query.OR,
					}},
				},
				BoolOperator: query.AND,
			}},
		}

		result, args, err := parser.buildQuery(chainID, expressions, limiter)
		expected := logsQuery(
			" WHERE chain_id = :chain_id " +
				"AND (block_timestamp = :block_timestamp_0 " +
				"AND (tx_hash = :tx_hash_0 OR event_sig = :event_sig_0)) " +
				"ORDER BY " + defaultSort)

		require.NoError(t, err)
		assert.Equal(t, expected, result)

		assertArgs(t, args, 4)
	})
}
