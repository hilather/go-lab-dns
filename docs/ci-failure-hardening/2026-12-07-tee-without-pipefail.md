# CI Failure Hardening Record

Incident/reference: Dependabot PR #79 (`github.com/modelcontextprotocol/go-sdk` 1.8.0 → 1.9.0), CI run 47633621663 (head f9e72e57); the same pattern is on every run of `ci.yml`
Date: 2026-12-07
Owner: Release engineering
Failed job: `unit` and `race` (concluded success although tests failed); `generated-file` and `changelog` and `web` correctly failed
Commit: 841b9617 (main at the time of the finding); fixed on top of 5e37baf

## Failure summary

On run 47633621663 the `unit` and `race` logs both contained `--- FAIL: TestVerifyGeneratedClean` (`generate: api/mcp/v1.json is stale; run make generate`) followed by `make: *** ... Error 1`, yet both jobs concluded `success`. The only job that turned red for that cause was `generated-file`, which runs `make verify-generated` without a pipe. The step shells in the log are `/usr/bin/bash -e {0}`.

The five test steps `unit`, `race`, `fuzz-smoke`, `parity` and `config-compat` run `make <target> | tee <name>.log`. With no `shell:` key GitHub runs the step as `bash -e {0}`: no `-o pipefail`, so the exit status of the pipeline is that of `tee` (always 0). A failing `make` therefore never failed the job.

The stale-MCP-manifest failure itself was specific to the #79 branch (the SDK bump changed the generated manifest); main was green with pipefail on. The defect was only the masking.

## Classification

- [ ] Product defect
- [ ] Test defect
- [ ] Race or nondeterminism
- [ ] Fixture/environment defect
- [ ] Dependency or supply-chain change
- [x] CI pipeline defect
- [ ] Proven transient external dependency

## Root cause

A pipeline's status is its last command's unless `pipefail` is set. GitHub's default Linux `run` shell (`bash -e {0}`) does not set it; only an explicit `shell: bash` (expanded to `bash --noprofile --norc -eo pipefail {0}`) or a script-level `set -o pipefail` does. `release.yml` already protected its `| tee` with `set -euo pipefail`; `ci.yml` did not. A green rerun would not have shown the gap.

## Immediate fix

`ci.yml`: the five `| tee` steps set `shell: bash -eo pipefail {0}`. `release.yml` is unchanged (its `tee` step starts with `set -euo pipefail`).

## Hardening added

- [x] Regression test
- [x] Better assertion or invariant check
- [ ] Deterministic fixture or fake clock/random source
- [ ] Explicit timeout and cleanup
- [ ] Improved failure diagnostics/artifact retention
- [ ] Dependency or image pinning
- [ ] Resource/race/leak check
- [ ] Narrow bounded retry for a proven external transient
- [x] Documentation/runbook update

`TestWorkflowTeePipesRunUnderPipefail` (`scripts/checktargets`) parses every `.github/workflows/*.yml` and fails when a step pipes into `tee` and neither the effective shell (step, job `defaults.run`, workflow `defaults.run`) nor an earlier uncommented `set ... -o pipefail` line in the script enables pipefail. `TestTeePipefailRules` locks the rules with synthetic workflows, including the default `bash -e {0}`, `sh`, a comment-only `set -o pipefail`, and `set` placed after the pipe.

## Why recurrence is less likely

A new `| tee` step without pipefail, in any workflow file, fails `make test` and the `unit` and `race` jobs. Because those jobs now run under pipefail themselves, a failing test can no longer be masked in them.

## Validation

- Against origin/main's `ci.yml` the new test fails and names the five steps; with the fix it passes.
- `bash -e -c 'false | tee /dev/null'` exits 0; `bash -eo pipefail -c 'false | tee /dev/null'` exits 1.
- The five tee-step make targets (`test`, `test-race`, `test-fuzz-smoke`, `test-parity`, `test-config-compat`) run locally under `set -o pipefail` on main all exit 0, so no test was failing on main behind the mask.
- `make format lint verify-generated test-docs test-changelog` and the full suite: see the pull request.

## Documentation and release impact

- `docs/14-release-engineering.md` (Required CI: pipefail rule; Last reviewed)
- `CHANGELOG.md` Unreleased / Changed
- This record

## Review

- [x] Root cause reviewed
- [x] Hardening reviewed
- [ ] All required CI passes
- [x] No check was bypassed or weakened
