# Transaction fixtures

These base64 wire transactions were fetched from Solana Edgenet (`https://edgenet.solana.com`, Agave `5.0.0-alpha.2`) with `maxSupportedTransactionVersion: 2`.

| File | Slot | Transaction ID | RPC index key |
| --- | ---: | --- | --- |
| `v2_ed25519.base64` | 1393817 | `839643e0a24cb47c03c649cba86b3cecc6c0b454ce539b3195302a20a196c820` | `3dbASdC4gCf1fUEiQqcHSEa6GQGKsH9hLYUFa5iRCpAt4xtSEDVdzVN4fyKFsWwS34YQH58nTMyxeQn11J4kKG6a` |
| `v2_mldsa44.base64` | 871931 | `77107a7d11ccfbf101a0e73f7f7c9429d6a8dd6d235e98dbe02aca36375cc0a3` | `3P4vqqgyLtmRhB3J6MVJwWjSzBNB2c2CDAtVEibFFKGR9by7iF1vZiRSGYUoEbsudVGngvmYF5fvxvvhreWDKMD8` |

The first transaction has one Ed25519 typed signature (65 bytes). The second has one ML-DSA-44 typed signature (3,734 bytes) and is 6,352 bytes on the wire, exercising the active 8 KiB limit.
