#!/usr/bin/env bash

set -euxo pipefail

INSTALL_URL="https://release.anza.xyz/v2.1.21/install"
if [ -n "${SOLANA_VERSION:-}" ]; then
  INSTALL_URL="https://release.anza.xyz/${SOLANA_VERSION}/install"
fi
sh -c "$(curl -sSfL "${INSTALL_URL}")"
echo "PATH=$HOME/.local/share/solana/install/active_release/bin:$PATH" >> $GITHUB_ENV
