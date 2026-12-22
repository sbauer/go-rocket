# AGENTS.md

Repository-specific guidelines for working on `go-rocket`.

## Workspace & Go Version Compatibility

- **Root module (`github.com/sbauer/go-rocket`):** Targets `go 1.14` in `go.mod` and is tested in CI against both **Go 1.14** and **Go stable**.
  - Keep root packages (`rocket`, `parsers`, `source`) strictly Go 1.14 compatible (avoid `any`, `slices`/`maps`, `min`/`max`, `t.TempDir()`, `os.ReadFile`/`io.ReadAll`, etc. until `go.mod` is upgraded).
  - Gate Go 1.18+ fuzz targets with both `//go:build go1.18` and `// +build go1.18`.
  - Keep the root module free of new external dependencies.
- **`rocketcast/` module (`github.com/sbauer/go-rocket/rocketcast`):** Targets `go 1.21` (wired via `go.work`) and is tested in CI against **Go stable**.

## Coding Conventions

- **Formatting & verification:** Before committing or pushing, run:
  - `gofmt -l .` (must produce no output)
  - `go vet ./...` and `go test -race -count=1 ./...` in both the repo root and `rocketcast/`
- **Explicit, contextual errors:** Wrap errors with `fmt.Errorf("...: %w", err)` and include section/frame/actor/property context. Never silently skip malformed, truncated, or unsupported data unless an explicit lenient option is requested.
- **Defensive binary & bitstream parsing:**
  - Use `attributeBits` sticky-error decoding for compound network attributes so truncation cannot be hidden mid-value.
  - Validate counts, slice bounds, and `uint32` → `int` conversions (`<= math.MaxInt32`) against malformed inputs.
  - Keep lookup tables (`knownClassParents`, `knownArchetypeClasses`, `readAttribute` switch cases) sorted alphabetically where grouped, and document any wire-format assumptions not yet verified against real replay fixtures.
- **Testing:**
  - Use the Go standard library `testing` package with table-driven subtests (`t.Run`); do not add new `stretchr/testify` usages.
  - Test both valid inputs and error/truncation/boundary cases.
  - For bit-level network attribute tests, append a trailing sentinel `1` bit (`assertNetworkAttribute`) as a cursor sanity check, and assert exact remaining bits (`remainingBits()`) when exact bit consumption must be proven even if the final payload bit is `1`.
  - Keep `go test ./...` completely offline-safe.
  - Document any added replay fixtures in `samples/boxcars/README.md` with their source commit and coverage notes (preserving `THIRD_PARTY_NOTICES` attribution).

## Pull Request & Merge Workflow

- Open pull requests against `main` from focused topic branches and link the relevant issue (`Fixes #<n>`).
- **Screenshots for UX/output changes:** Include screenshots in the PR description body whenever a change affects the visual output or user experience of a tool (such as `rocketcast`).
- **Auto-merge after two clean reviews:** For non-draft PRs in this repository, you may automatically squash-merge once **all** of the following are true for a captured `<verified-sha>`:
  1. All CI checks (`Go 1.14`, `Go stable`, `Rocketcast`) are green on `<verified-sha>`.
  2. There are zero unresolved review threads.
  3. The PR has at least **two clean reviews** (no bugs, issues, or requested changes) on `<verified-sha>`.
- Pin the merge command to the verified commit SHA (`gh pr merge <PR> --squash --delete-branch --match-head-commit <verified-sha>`). If `HEAD` changes before merging, re-run the checks on the new SHA.
- Immediately cancel any active PR event listener/monitoring once the PR is merged or closed, and clean up the local branch.
