# Verification Evidence: TASK-ID

**Task:** TASK-ID  
**Commit:** full-commit-sha  
**Environment:** OS, Go/tool versions, relevant container image digests  
**Verified By:** agent-or-human-id  
**Verified At:** RFC3339 timestamp
**Verification Profile:** canonical

## Canonical Verification

Run `make verify-all` (`scripts/verify/all.sh`) and record one row per step.
`check-tasks.py --sdd` requires this section and a `0` exit for each command
when the task packet declares `**Verification Profile:** canonical`.

| Canonical command | Exit | Evidence |
|-------------------|------|----------|
| `docker info` (daemon ServerVersion) | 0 | observed server version |
| `./scripts/dev/setup.sh --check` | 0 | check summary |
| `./scripts/test/unit.sh` | 0 | unit summary |
| `./scripts/test/integration.sh -- -count=1` | 0 | live Testcontainers summary |
| `./scripts/test/contract.sh` | 0 | contract summary or "no packages yet" |
| `go test -race -count=1 ./...` | 0 | zero races |
| `make lint` | 0 | 0 issues |
| `make nilaway` | 0 | no findings |
| `./tasks/scripts/gate-check.sh <GATE>` | 0 | gate result |
| `python3 tasks/scripts/check-tasks.py --format --graph --sdd --specs --events --codes` | 0 | OK |

## Requirement Coverage

| Requirement/Scenario | Test or Inspection | Result | Artifact |
|----------------------|--------------------|--------|----------|
| TASK-ID-R01 | Test name or review | pass/fail | path or CI URL |

## Commands

Record exact commands and exit status. Summarize output and link durable reports;
do not paste unbounded logs.

## Deviations and Residual Risk

None, or link the accepted ADR/risk owner and follow-up task.

