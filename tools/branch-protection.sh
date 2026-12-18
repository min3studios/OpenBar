#!/usr/bin/env bash
# Apply strict protection to main. Needs admin: gh auth status.
# Usage: [APPROVALS=1 CODEOWNER_REVIEW=true] tools/branch-protection.sh owner/repo
# Defaults suit a solo maintainer (GitHub bars approving your own PR): every change
# still needs a PR and green checks. Raise APPROVALS once a second reviewer exists.
set -euo pipefail
repo=${1:?usage: branch-protection.sh owner/repo}
gh api -X PUT "repos/$repo/branches/main/protection" --input - <<JSON
{
  "required_status_checks": {"strict": true, "contexts": [
    "Test (ubuntu-latest)", "Test (macos-15)", "Test (windows-latest)",
    "Cross-compile & Tools", "Branch and title", "Hygiene"
  ]},
  "enforce_admins": true,
  "required_pull_request_reviews": {"required_approving_review_count": ${APPROVALS:-0}, "dismiss_stale_reviews": true, "require_code_owner_reviews": ${CODEOWNER_REVIEW:-false}},
  "required_linear_history": true,
  "allow_force_pushes": false,
  "allow_deletions": false,
  "required_conversation_resolution": true,
  "restrictions": null
}
JSON
gh api -X PATCH "repos/$repo" -F allow_squash_merge=true -F allow_merge_commit=false -F allow_rebase_merge=false -F delete_branch_on_merge=true >/dev/null
echo "protection applied to $repo:main"
