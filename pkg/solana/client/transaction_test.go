package client

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
	"github.com/stretchr/testify/require"
)

func TestDecodeV2Transaction(t *testing.T) {
	tests := []struct {
		name           string
		fixture        string
		transactionID  string
		expectedIndex  string
		instructionLen int
	}{
		{
			name:           "Ed25519",
			fixture:        "v2_ed25519.base64",
			transactionID:  "839643e0a24cb47c03c649cba86b3cecc6c0b454ce539b3195302a20a196c820",
			expectedIndex:  "3dbASdC4gCf1fUEiQqcHSEa6GQGKsH9hLYUFa5iRCpAt4xtSEDVdzVN4fyKFsWwS34YQH58nTMyxeQn11J4kKG6a",
			instructionLen: 1,
		},
		{
			name:           "ML-DSA-44",
			fixture:        "v2_mldsa44.base64",
			transactionID:  "77107a7d11ccfbf101a0e73f7f7c9429d6a8dd6d235e98dbe02aca36375cc0a3",
			expectedIndex:  "3P4vqqgyLtmRhB3J6MVJwWjSzBNB2c2CDAtVEibFFKGR9by7iF1vZiRSGYUoEbsudVGngvmYF5fvxvvhreWDKMD8",
			instructionLen: 1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			raw := readTransactionFixture(t, test.fixture)
			decoded, err := DecodeTransactionWithMeta(rpc.TransactionWithMeta{
				Transaction: rpc.DataBytesOrJSONFromBytes(raw),
				Version:     transactionVersionV2,
			})
			require.NoError(t, err)
			require.NotNil(t, decoded.Transaction)
			assertV2Decode(t, decoded, test.transactionID, test.expectedIndex, test.instructionLen)

			var result rpc.GetTransactionResult
			payload := fmt.Sprintf(`{"slot":1,"transaction":["%s","base64"],"meta":null,"version":2}`, base64.StdEncoding.EncodeToString(raw))
			require.NoError(t, json.Unmarshal([]byte(payload), &result))
			fromResult, err := DecodeTransactionResult(&result)
			require.NoError(t, err)
			assertV2Decode(t, fromResult, test.transactionID, test.expectedIndex, test.instructionLen)
		})
	}
}

func assertV2Decode(t *testing.T, decoded *DecodedTransaction, transactionID, expectedIndex string, instructionLen int) {
	t.Helper()
	require.Equal(t, transactionID, hex.EncodeToString(decoded.Hash[:32]))
	require.Equal(t, expectedIndex, decoded.Hash.String())
	require.Equal(t, solana.MessageVersionV1, decoded.Transaction.Message.GetVersion())
	require.Len(t, decoded.Transaction.Message.Instructions, instructionLen)
	require.Empty(t, decoded.Transaction.Signatures, "typed signatures must not be truncated into solana.Signature")
}

func TestDecodeLegacyTransaction(t *testing.T) {
	signature := solana.Signature{1, 2, 3}
	tx := solana.Transaction{Signatures: []solana.Signature{signature}}
	raw, err := tx.MarshalBinary()
	require.NoError(t, err)

	decoded, err := DecodeTransactionWithMeta(rpc.TransactionWithMeta{
		Transaction: rpc.DataBytesOrJSONFromBytes(raw),
		Version:     rpc.LegacyTransactionVersion,
	})
	require.NoError(t, err)
	require.Equal(t, signature, decoded.Hash)
	require.Equal(t, signature, decoded.Transaction.Signatures[0])
}

func TestDecodeV2TransactionErrors(t *testing.T) {
	valid := readTransactionFixture(t, "v2_ed25519.base64")

	t.Run("missing wire data", func(t *testing.T) {
		_, err := DecodeTransactionWithMeta(rpc.TransactionWithMeta{
			Transaction: &rpc.DataBytesOrJSON{},
			Version:     transactionVersionV2,
		})
		require.ErrorContains(t, err, "requires base64 wire encoding")
	})

	t.Run("wrong version prefix", func(t *testing.T) {
		raw := append([]byte(nil), valid...)
		raw[0] = messageVersionV1Prefix
		_, err := decodeV2Transaction(raw)
		require.ErrorContains(t, err, "invalid v2 message version prefix")
	})

	t.Run("unknown signature scheme", func(t *testing.T) {
		raw := append([]byte(nil), valid...)
		raw[len(raw)-typedSignatureEd25519Length] = 0x02
		_, err := decodeV2Transaction(raw)
		require.ErrorContains(t, err, "unsupported typed signature scheme 0x02")
	})

	t.Run("truncated signature", func(t *testing.T) {
		_, err := decodeV2Transaction(append([]byte(nil), valid[:len(valid)-1]...))
		require.ErrorContains(t, err, "is truncated")
	})

	t.Run("trailing data", func(t *testing.T) {
		raw := append(append([]byte(nil), valid...), 0x00)
		_, err := decodeV2Transaction(raw)
		require.ErrorContains(t, err, "trailing bytes")
	})
}

func TestValidateTypedSignaturesMixed(t *testing.T) {
	data := make([]byte, typedSignatureEd25519Length+typedSignatureMLDSA44Length)
	data[0] = 0x00
	data[typedSignatureEd25519Length] = 0x01
	require.NoError(t, validateTypedSignatures(data, 2))
}

func readTransactionFixture(t *testing.T, name string) []byte {
	t.Helper()
	encoded, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
	require.NoError(t, err)
	return raw
}
