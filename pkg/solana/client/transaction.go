package client

import (
	"fmt"

	bin "github.com/gagliardetto/binary"
	"github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
	"github.com/zeebo/blake3"
)

const (
	transactionVersionV2 = rpc.TransactionVersion(2)

	messageVersionV1Prefix = 0x81
	messageVersionV2Prefix = 0x82

	typedSignatureEd25519Length = 1 + solana.SignatureLength
	typedSignatureMLDSA44Length = 1 + 1 + 1312 + 2420

	transactionIDDomain = "solana-tx-message-v1"
)

// DecodedTransaction contains the fields needed by block and transaction readers.
// Transaction.Signatures is empty for v2 because solana.Signature cannot represent
// variable-length typed signatures. Hash is the legacy first signature through v1,
// or the signature-shaped v2 RPC index key.
type DecodedTransaction struct {
	Transaction *solana.Transaction
	Hash        solana.Signature
}

// DecodeTransactionWithMeta decodes a transaction returned in a block.
func DecodeTransactionWithMeta(txWithMeta rpc.TransactionWithMeta) (*DecodedTransaction, error) {
	if txWithMeta.Transaction == nil {
		return nil, fmt.Errorf("transaction is nil")
	}
	raw := txWithMeta.Transaction.GetBinary()
	if isV2Transaction(txWithMeta.Version, raw) {
		return decodeV2Transaction(raw)
	}
	return decodeLegacyTransaction(txWithMeta.GetTransaction())
}

// DecodeTransactionResult decodes a transaction returned by getTransaction.
func DecodeTransactionResult(result *rpc.GetTransactionResult) (*DecodedTransaction, error) {
	if result == nil {
		return nil, fmt.Errorf("transaction result is nil")
	}
	if result.Transaction == nil {
		return nil, fmt.Errorf("transaction is nil")
	}
	raw := result.Transaction.GetBinary()
	if isV2Transaction(result.Version, raw) {
		return decodeV2Transaction(raw)
	}
	return decodeLegacyTransaction(result.Transaction.GetTransaction())
}

func isV2Transaction(version rpc.TransactionVersion, raw []byte) bool {
	return version == transactionVersionV2 || (len(raw) > 0 && raw[0] == messageVersionV2Prefix)
}

func decodeLegacyTransaction(tx *solana.Transaction, err error) (*DecodedTransaction, error) {
	if err != nil {
		return nil, err
	}
	if tx == nil {
		return nil, fmt.Errorf("transaction is nil")
	}
	decoded := &DecodedTransaction{Transaction: tx}
	if len(tx.Signatures) > 0 {
		decoded.Hash = tx.Signatures[0]
	}
	return decoded, nil
}

func decodeV2Transaction(raw []byte) (*DecodedTransaction, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("v2 transaction requires base64 wire encoding")
	}
	if raw[0] != messageVersionV2Prefix {
		return nil, fmt.Errorf("invalid v2 message version prefix: expected 0x%02x, got 0x%02x", messageVersionV2Prefix, raw[0])
	}

	// V2 uses the V1 message layout. Decode a copy as V1, while retaining the
	// original V2 bytes for the transaction ID.
	messageBytes := append([]byte(nil), raw...)
	messageBytes[0] = messageVersionV1Prefix
	decoder := bin.NewBinDecoder(messageBytes)
	var message solana.Message
	if err := message.UnmarshalV1(decoder); err != nil {
		return nil, fmt.Errorf("unable to decode v2 message: %w", err)
	}
	messageLength := len(raw) - decoder.Remaining()

	if err := validateTypedSignatures(raw[messageLength:], int(message.Header.NumRequiredSignatures)); err != nil {
		return nil, err
	}

	// Agave's v2 RPC index key is the BLAKE3 message ID followed by 0xff
	// padding. Keep the derivation isolated to this decoder while the RPC
	// transaction-ID specification is finalized.
	hasher := blake3.New()
	_, _ = hasher.Write([]byte(transactionIDDomain))
	_, _ = hasher.Write(raw[:messageLength])
	id := hasher.Sum(nil)

	var indexKey solana.Signature
	copy(indexKey[:32], id)
	for i := 32; i < len(indexKey); i++ {
		indexKey[i] = 0xff
	}

	return &DecodedTransaction{
		Transaction: &solana.Transaction{Message: message},
		Hash:        indexKey,
	}, nil
}

func validateTypedSignatures(data []byte, count int) error {
	offset := 0
	for i := 0; i < count; i++ {
		if offset >= len(data) {
			return fmt.Errorf("v2 transaction: missing typed signature %d of %d", i+1, count)
		}
		scheme := data[offset]
		var length int
		switch scheme {
		case 0x00:
			length = typedSignatureEd25519Length
		case 0x01:
			length = typedSignatureMLDSA44Length
		default:
			return fmt.Errorf("v2 transaction: unsupported typed signature scheme 0x%02x at index %d", scheme, i)
		}
		if len(data)-offset < length {
			return fmt.Errorf("v2 transaction: typed signature %d of %d is truncated: need %d bytes, have %d", i+1, count, length, len(data)-offset)
		}
		offset += length
	}
	if offset != len(data) {
		return fmt.Errorf("v2 transaction: %d trailing bytes after typed signatures", len(data)-offset)
	}
	return nil
}
