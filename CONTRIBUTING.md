# Contributing

One focused problem per branch, one branch per PR. `main` is always releasable and only changes through a reviewed PR.

## Branches

Cut every branch from an up-to-date `main`, named `<type>/<short-kebab-summary>`:

| Type | Use for | Example |
|---|---|---|
| `feat/` | New user-visible capability | `feat/agent-panel` |
| `fix/` | Bug fix | `fix/legend-overflow` |
| `perf/` | Measured speed or memory change | `perf/incremental-ema` |
| `refactor/` | Behavior-preserving restructure | `refactor/split-indicator-view` |
| `chore/` | Removals, deps, tooling, data-source changes | `chore/remove-tradingview-scanner` |
| `docs/` | Docs and README only | `docs/data-sources` |
| `test/` | Tests only | `test/pine-security-gaps` |
| `release/` | Release cuts (`release/0.21.0`) | |

Work on several problems at once in separate `git worktree` checkouts, not stacked on one branch.

## Commits

[Conventional Commits](https://www.conventionalcommits.org): `type(scope): summary`, imperative, under 72 characters, with a body that says why when it is not obvious.

```
fix(indicator): keep the legend's buttons on the chart past long inputs
chore(market): remove the TradingView scanner and logo feeds
```

Never commit scratch tests (`work/zz_*_test.go`) or `outputs/`.

## Pull requests

- The title is the commit it would squash to, in the same form.
- Fill in the PR template: why, changes, verification.
- Every UI or chart change needs an offline `ui.Tester` test. Default tests never touch the network.
- New data sources must be added to `DATA_SOURCES.md` with their terms before they merge.
- Squash-merge, then delete the branch.

## Local checks

```sh
cd work && go vet ./... && go test -count=1 ./...
```

The module needs Go 1.27.3. If your toolchain is older, set `GOTOOLCHAIN=go1.27.3`.
