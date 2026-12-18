#!/usr/bin/env bash
# Fail when non-test Go code contacts a host missing from DATA_SOURCES.md or on its banned list.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

ignore='^(github\.com|raw\.githubusercontent\.com|api\.github\.com|www\.w3\.org|schemas\.[a-z.]+|localhost|127\.[0-9.]+|10\.[0-9.]+|[a-z]\.test|x|evil\.example|.*\.invalid|.*\.example|example\.(com|org))$'
banned='(^|\.)(tradingview\.com|yahoo\.com|nasdaqtrader\.com|nseindia\.com|cboe\.com|sinajs\.cn|naver\.com|eastmoney\.com|gtimg\.cn|financialmodelingprep\.com)$'

hosts=$(grep -rhoE 'https?://[A-Za-z0-9._-]+' --include='*.go' work \
  --exclude='*_test.go' --exclude-dir=lang | sed -E 's#https?://##' | sort -u)
documented=$(grep -oE '`[A-Za-z0-9._-]+\.[A-Za-z]{2,}`' DATA_SOURCES.md | tr -d '`' | sort -u)

fail=0
for h in $hosts; do
  [[ "$h" =~ $ignore ]] && continue
  if [[ "$h" =~ $banned ]]; then echo "banned host in code: $h"; fail=1; continue; fi
  grep -qxF "$h" <<<"$documented" || { echo "undocumented host: $h (add it to DATA_SOURCES.md)"; fail=1; }
done
exit $fail
