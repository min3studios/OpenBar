#!/usr/bin/env bash
# One-time per clone: use the repo's hooks.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
git config core.hooksPath .githooks
echo "hooks enabled (.githooks): commit-msg, pre-commit, pre-push"
