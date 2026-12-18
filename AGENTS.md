# AGENTS.md

OpenBar is a native Go + MyGo desktop charting app (`work/` is the Go module root).

## Default Workflow: Use `pstack` (`poteto-mode`)

Before exploring code, fixing issues, reviewing PRs, or writing features, load the **`pstack`** (`poteto-mode`) skill and use it as the primary method to analyze and solve the task.

- Match the request to a `pstack` playbook (`Investigation`, `Bug fix`, `Perf issue`, `Feature`, `Refactoring`, `Shipping`, `Opening a PR`) before editing.
- Apply `pstack` core principles explicitly:
  - **Fix Root Causes**: reproduce first, trace to the first wrong decision, and fix the pattern rather than adding surface guards.
  - **Explain the Number**: profile and verify every performance or speedup claim with real measurements before acting on it.
  - **Subtract Before You Add**: remove dead code and redundant steps before introducing new abstractions.
  - **Build the Lever**: automate repeatable checks, codemods, or repros as runnable scripts/CLIs instead of manual steps.
  - **Prove It Works**: verify against the real binary, real test output, and real diff before declaring done.
  - **Encode Lessons in Structure**: turn recurring review feedback into tests, linters, or CI gates instead of longer prose.
- Run `/deslop` (or manually strip filler, redundant comments, and dead code from the diff) before committing.

## Fast Commands

```sh
# Offline full test suite (~9s, runs in CI on macOS / Windows / Linux)
cd work && go test ./...

# Targeted package test (<0.5s)
cd work && go test -count=1 ./pine ./lang ./signalbot

# Race detector check
cd work && go test -race ./pine ./lang ./market ./signalbot

# Reproduce a Pine Script compatibility issue offline (<1ms)
cd work && go run ./cmd/pinecheck path/to/script.pine
cd work && go run ./cmd/pinecheck -markdown < issue.md

# Sync third-party license bundle after touching work/go.mod
go run tools/licenses.go

# Release workflow (one-time setup installs mygo, go-winres, openbar-release)
go run tools/release.go setup
openbar-release changelog 0.12.14
openbar-release cut 0.12.14 -mode local   # local parallel build + concurrent upload
openbar-release cut 0.12.14 -mode tag     # tag push for GitHub Actions release
```

## Non-Negotiable Repository Invariants

1. **Bilingual UI (zh-CN / en)**: Every user-visible Chinese string must go through `lang.T` or `lang.F` with a matching translation in `work/lang/en.go`. `go test ./lang` and `TestEnglishShowsNoChinese` must pass.
2. **Offline, Deterministic Tests**: Every UI or chart fix must add an offscreen `ui.Tester` test built on `testApp()` (which stubs all HTTP clients and icon loaders). Never make real network requests in default `go test ./...`; live market tests must require `CANDLE_LIVE=1`.
3. **Cross-Platform Parity**: Account for macOS (`darwin/arm64`) and Windows (`windows/amd64`) differences (HiDPI scaling, font metrics, file paths, hidden files). Keep `go vet ./...` clean on both targets.
4. **Pine Script Issues**: Always reproduce first with `go run ./cmd/pinecheck`, then add a focused regression test in `work/pine/`.
5. **Licenses**: Any change to `work/go.mod` must run `go run tools/licenses.go` so `TestLicensesHaveEveryModule` stays green.
6. **PR & Worktree Hygiene**: Keep one focused problem per PR. When solving multiple issues concurrently, use separate `git worktree` checkouts instead of stacking unrelated edits on `main`. Never commit scratch tests (`work/zz_*_test.go`) or `outputs/`.

## Agent Pipeline Rules (strict)

These apply to every AI agent working in this repo. Humans follow [CONTRIBUTING.md](CONTRIBUTING.md); agents follow both.

1. **Own branch, own worktree.** One task = one `<type>/<kebab-summary>` branch cut from fresh `main`, in its own `git worktree` when other work is open. Never commit to `main`, never force-push, never rewrite pushed history.
2. **Run `tools/setup-hooks.sh` once per clone.** Do not bypass hooks with `--no-verify`; fix what they report.
3. **One problem per PR, under 600 changed lines.** If the diff grows past that, stop and split it.
4. **Conventional commits only**: `type(scope): summary`. Commit after each verified step, not in one dump at the end.
5. **Prove it before opening a PR**: `cd work && go vet ./... && go test -count=1 ./...` output goes in the PR description. No claim without a run.
6. **No new network endpoints without `DATA_SOURCES.md`.** Any new host in non-test Go code needs an entry with its terms and risk rating, or CI fails. Undocumented or scraped endpoints (no public API docs, spoofed headers) are not allowed.
7. **Never touch secrets or release identity** (`work/mygo.json` keys, update keys, `.env`, exchange API keys) except in a PR whose only purpose is that change.
8. **Push and merge are the human's call.** Agents may commit locally; push, PR creation, merging and branch-protection changes need explicit approval for that action.
9. **Trading code is high-risk.** Changes to `real_trading*.go`, the agent API, or any order-placing path need a test proving the default is paper/no-op, and a human reviewer (see CODEOWNERS).
