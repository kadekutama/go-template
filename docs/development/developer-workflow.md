# Developer Workflow & Makefile Guide

This document is the definitive operational guide for software engineers and AI agents working on this repository. It provides a step-by-step walkthrough of the developer lifecycle: from initial machine bootstrapping, local dependency management, and database migrations, to day-to-day coding, formatting, linting, and local testing.

---

## 1. Overview & Tooling Architecture

This repository uses **Pixi** (`~/.pixi/bin`) to provide a hermetic, reproducible toolchain across developers and CI environments without polluting global system paths or external editor configurations (e.g. Zed, VS Code).

```
   ┌────────────────────────────────────────────────────────┐
   │                    Developer Machine                   │
   │  ┌──────────────────────────────────────────────────┐  │
   │  │   Pixi Isolated Environment (~/.pixi/bin)        │  │
   │  │   - Go 1.27.1 Toolchain                          │  │
   │  │   - Clang / Clang++ (CGO Compiler for -race)     │  │
   │  │   - GNU Make & Shellcheck                        │  │
   │  │   - Docker CLI & Docker Compose v2               │  │
   │  │   - gopls (Go Language Server)                   │  │
   │  │   - goimports, golangci-lint, mockery, etc.      │  │
   │  └──────────────────────────┬───────────────────────┘  │
   │                             │                          │
   │                             ▼                          │
   │  ┌──────────────────────────────────────────────────┐  │
   │  │   Makefile Commands (make <target>)              │  │
   │  │   - setup / deps / dev-up / migrate-up           │  │
   │  │   - fmt / fmt-check / gopls-check / lint         │  │
   │  │   - test-unit / test-race / test-integration     │  │
   │  │   - verify / build-all                           │  │
   │  └──────────────────────────────────────────────────┘  │
   └────────────────────────────────────────────────────────┘
```

---

## 2. Phase 1: Environment Setup & Toolchain Bootstrapping

Before writing code or running tests, you must initialize the local toolchains and dependencies.

### Step 1: Run the Bootstrap Script
Run the single setup command:
```bash
make setup
# Or directly: ./scripts/dev/setup.sh
```

**What this automatically does:**
1. Installs `pixi` (if not already present).
2. Installs core compilers and system binaries via Pixi (`go`, `clang`, `clang++`, `make`, `shellcheck`, `docker-cli`, `docker-compose`, `kubectl`, `k6`, `syft`, `gopls`).
3. Persistently configures CGO (`go env -w CGO_ENABLED=1 CC=clang`) so the Go race detector (`-race`) works out-of-the-box.
4. Downloads and cryptographically verifies Go modules (`go mod download && go mod verify`).
5. Installs Go CLI developer tools (`goimports`, `golangci-lint` v2.13.2, `govulncheck`, `gosec`, `go-licenses`, `mockery`, `buf`, `oapi-codegen`, `air`, `migrate`) and links them into `~/.pixi/bin`.

### Step 2: Configure Your Shell PATH
Ensure `~/.pixi/bin` is in your PATH. Add this line to your `~/.bashrc`, `~/.zshrc`, or local environment:
```bash
export PATH="$HOME/.pixi/bin:$PATH"
```

### Step 3: Inspect Status
Verify that all tools and toolchains report `[OK]`:
```bash
./scripts/dev/setup.sh --check
```

---

## 3. Phase 2: Local Services & Dependencies

The ledger system relies on a multi-node distributed dependency architecture:

### Start a Local Compose Group
```bash
make dev-up                    # ha: Citus/Patroni and its etcd quorum
make dev-up STACK=nats         # single NATS Core instance
make dev-up STACK=redpanda     # single broker plus Console
make dev-logs STACK=ha
make dev-down STACK=redpanda   # stops only this group; retains containers and data
```

Use Docker Compose 2.20 or newer for `include`. The Make targets prefer
`docker compose` and fall back to the standalone `docker-compose` from Pixi.
The parent `deployments/docker/compose.stack.yml` imports the existing topology.
The HA group retains Citus 14.2.0 / PostgreSQL 18.x, Patroni 4.1.5 and three
etcd 3.7.4 members. NATS uses `nats:2.15.3-alpine` so its HTTP health probe
has `wget`; Redpanda uses 26.3.1 with Console 3.15.0. Local host clients use
`localhost:9092`, and Compose clients use `redpanda-1:29092`. These groups do not
provide the broader Valkey, OpenBao, MailDev, or observability stacks.

`make dev-down` is non-destructive: it stops the requested group's containers
and keeps their mounts attached, including the broker's anonymous data volume.
The existing HA-only entry point uses the same project and volume names as
the parent. Do not run a standalone messaging project and the parent group
at the same time on the same published ports.

The existing HA container names and published bindings are unchanged. Run
one HA project per Docker host and use a trusted development host or firewall
the published ports; the local etcd and Patroni control endpoints are not
intended for network exposure.

### Advanced Multi-Node & HA Profiles
`make dev-up STACK=ha` builds the shared Patroni image before starting the
group. For the HA-only entry point, build the same image explicitly:

```bash
docker compose -f deployments/docker/docker-compose.citus-patroni.yml build citus-coordinator
docker compose -f deployments/docker/docker-compose.citus-patroni.yml up -d --no-build
```

### Inspect Dependency Logs
```bash
make dev-logs
```
Tails the real-time logs of the running Docker containers.

### Stop Local Dependencies
```bash
make dev-down
```
Stops the Docker containers when development work is paused or finished.

---

## 4. Phase 3: Database Migrations & Schema Evolution

Schema migrations are managed with a **Hybrid Migration Architecture** pairing **Pressly Goose v3** (embedded runtime engine + CLI) and **Ariga Atlas** (pre-deployment CI safety linter & Merkle tree verifier) per [ADR-018](../architecture/ADR-018-database-migrations-goose-and-atlas.md). Migrations live under `internal/infrastructure/database/migration/versions/`.

### Why Goose v3 + Atlas Over Legacy Tooling (Custom Runner & `golang-migrate`)

| Problem in Multi-Engineer Teams | Legacy Runner / CLI Limitations | Goose v3 + Atlas Resolution |
| :--- | :--- | :--- |
| **Concurrent Branch Merge Conflicts** | Strict sequential integer check (`version != index+1`) in custom runner halts deployment on out-of-order PR merges. | **Preserved 1..4 integers + 14-digit UTC timestamps** (`YYYYMMDDHHMMSS`) with out-of-order execution (`-allow-missing`). Feature squads merge independently without lockouts. |
| **Distributed DDL & Citus Sharding** | Custom runner hardcoded `BeginTx` transaction wrapper around every file. Citus `create_distributed_table` and PostgreSQL `CREATE INDEX CONCURRENTLY` strictly fail inside transaction blocks. | Native **`-- +goose NO TRANSACTION`** annotation executes distributed DDL and non-blocking indexing cleanly outside transaction blocks. |
| **Destructive DDL & Silent Lock Outages** | Custom runner blindly executes SQL without safety checks. Accidental table rewrites lock 100M-row tables in production. | **Ariga Atlas dynamic CI linting** (`atlas migrate lint`) runs against ephemeral dev containers to detect table locks and destructive operations before merge. |
| **Historical Migration Tampering** | No checksum manifest. Silent modifications in historical files create untracked schema drift. | **Atlas Merkle tree manifest (`atlas.sum`)** cryptographically verifies migration immutability (`atlas migrate validate`). |
| **Pure-Compute Data Transformations** | Custom runner supports SQL only. | Native **programmatic Go migrations** (`goose.AddMigrationContext`) allow deterministic in-process compute. (External network calls are forbidden in migrations; service-coupled backfills run in Epic E14 background jobs). |

### Migration Commands Reference

```bash
# Apply all pending migrations
make migrate-up
# Or via script: ./scripts/db/migrate.sh up

# Roll back the latest migration step (strictly reversible)
make migrate-down
# Or via script: ./scripts/db/migrate.sh down 1

# Check current migration version and pending status
make migrate-status
# Or via script: ./scripts/db/migrate.sh status

# Create a new 14-digit UTC timestamped migration (auto-updates atlas.sum)
make migrate-create NAME=add_merchants_table
# Creates: internal/infrastructure/database/migration/versions/<YYYYMMDDHHMMSS>_add_merchants_table.sql

# Lint migrations with Atlas (pre-deployment safety gate)
make migrate-lint
# Or via script: ./scripts/db/migrate.sh lint

# Seed development data (idempotent dev plan via cmd/seed)
make db-seed
# Or via script: ./scripts/db/seed.sh

# Reset database (drops public schema, re-migrates from scratch, seeds dev data)
make db-reset
# Or via script: ./scripts/db/reset.sh
```

### Migration File Annotations & Guidelines

1. **Standard DDL with Multi-line Blocks**:
   Enclose stored procedures, triggers, or anonymous `DO $$ ... $$` blocks with `-- +goose StatementBegin` and `-- +goose StatementEnd`:
   ```sql
   -- +goose Up
   -- +goose StatementBegin
   CREATE OR REPLACE FUNCTION audit_trigger()
   RETURNS trigger AS $$
   BEGIN
       RETURN NEW;
   END;
   $$ LANGUAGE plpgsql;
   -- +goose StatementEnd

   -- +goose Down
   -- +goose StatementBegin
   DROP FUNCTION IF EXISTS audit_trigger();
   -- +goose StatementEnd
   ```

2. **Non-Transactional Citus & Concurrent Indexing**:
   Always place `-- +goose NO TRANSACTION` at the top of the file when running `SELECT create_distributed_table(...)` or `CREATE INDEX CONCURRENTLY`:
   ```sql
   -- +goose NO TRANSACTION
   -- +goose Up
   SELECT create_distributed_table('ledger_entries', 'account_id');
   CREATE INDEX CONCURRENTLY idx_entries_created_at ON ledger_entries (created_at);

   -- +goose Down
   DROP INDEX CONCURRENTLY IF EXISTS idx_entries_created_at;
   ```

3. **Pre-PR Safety Check**:
   Always execute `make migrate-lint` prior to opening a Pull Request. Atlas will verify `atlas.sum` hash integrity and simulate the migration against an ephemeral database container to detect lock hazards or destructive operations.

### Architecture Note: Why Migrations & Seeding Are Decoupled from `main.go`
In this repository, database migrations and seeding are deliberately decoupled from application server startup binaries (`cmd/rest`, `cmd/grpc`, `cmd/cron`, etc.):
1. **Multi-Pod Concurrency**: Prevents schema lock contention, readiness probe timeouts, and `ACCESS EXCLUSIVE` table lock queuing when multiple pods autoscale concurrently.
2. **Least Privilege Security**: Runtime pods run as `app_user` (DML only: `SELECT`, `INSERT`, `UPDATE`). Administrative DDL credentials (`CREATE TABLE`, `ALTER TABLE`) are strictly restricted to isolated migration jobs in CI/CD.
3. **Accidental Seeding Protection**: Keeps dev seed logic completely out of production server binaries.
4. **Zero-Downtime Deployments**: Enables the Expand/Contract rollout pattern during blue-green and canary releases.

For deep architectural rationale on persistence, the transactional outbox pattern, and concurrency control, see [docs/infrastructure/README.md](../infrastructure/README.md).

---

## 5. Phase 4: Code Generation & Artifacts

Whenever you modify API schemas or internal port interfaces:

### Regenerate All Code Artifacts
```bash
make generate
```
Executes code generation pipelines:
- `scripts/generate/mocks.sh`: Regenerates `testify/mock` implementations using `mockery`.
- `scripts/generate/proto.sh`: Compiles Protobuf definitions using `buf`.
- `scripts/generate/gqlgen.sh`: Generates GraphQL resolvers using `gqlgen`.
- `scripts/generate/openapi.sh`: Generates Echo REST server DTOs from OpenAPI specs using `oapi-codegen`.

### Regenerate Mocks Only
```bash
make generate-mocks
```
Regenerates mocks for ports defined in `internal/domain/repository` and `internal/application/port`.

---

## 6. Phase 5: Day-to-Day Coding & Formatting

### Why We Use BOTH `gofmt` and `goimports`

A common question is: *Why do we need both `gofmt` and `goimports`?*

| Tool | Primary Capability | What It Lacks |
|---|---|---|
| **`gofmt -s`** | Official syntax formatter; performs **AST code simplification** (e.g. simplifying composite literals, slice bounds). | Does **NOT** manage imports (cannot add missing packages, remove unused ones, or group internal vs external packages). |
| **`goimports -local <module>`** | Automatically discovers and adds missing imports; removes unused imports; groups imports into 3 distinct sections (stdlib, 3rd-party, local project). | Does **NOT** perform `gofmt -s` AST code simplification. |

Because neither tool completely replaces the other, our repository combines them into a single, unified formatting pipeline:

### Format Code
```bash
make fmt
```
Executes:
1. `gofmt -s -w .` (simplifies code and applies standard indentation).
2. `goimports -local github.com/kadekutama/go-template -w .` (organizes, sorts, and groups imports cleanly).

### Check Formatting (Without Modifying)
```bash
make fmt-check
```
Used in CI and pre-commit checks. Returns exit code `0` if all files match formatting standards, or prints failing filenames and exits with code `1`.

### Build Verification
```bash
make build
```
Compiles all Go packages across the repository without emitting output binaries. Catches compile-time syntax errors quickly.

### Build Application Binaries
```bash
make build-all
```
Builds the 5 release binaries into `bin/`:
- `bin/rest-api`
- `bin/grpc-api`
- `bin/graphql-api`
- `bin/consumer`
- `bin/cron`

---

## 7. Phase 6: Static Analysis & Strict Linting

We enforce zero-warning code hygiene.

### Run Strict Linter
```bash
make lint
```
Executes the comprehensive 4-stage quality gate:
1. **Formatting Check (`fmt-check`)**: Verifies code simplification (`gofmt -s`) and import grouping (`goimports`).
2. **Compiler Diagnostics (`gopls-check`)**: Runs `gopls check` across all Go source files to detect typecheck failures, unexported field violations, and signature mismatches.
3. **Strict Static Analysis (`golangci-lint`)**: Runs `golangci-lint` with strict linters enabled:
   - `gocyclo <= 12` (cyclomatic complexity)
   - `errcheck` (unchecked errors)
   - `gosec` (security vulnerabilities)
   - `govet`, `staticcheck`, `unused`, `goconst`, `unparam`, `bodyclose`, `noctx`.
4. **Shell Script Analysis (`shellcheck`)**: Lints all bash scripts under `scripts/`.

### Run Go Vet
```bash
make vet
```
Runs standard Go compiler vet diagnostics.

---

## 8. Phase 7: The Testing Pyramid

Testing in this repository follows the strict test pyramid.

```
                  / \
                 /   \
                / E2E \          Few, slow (Chaos / k6)
               /-------\
              / Contract\        Pact contracts (make test-contract)
             /-----------\
            / Integration \      Real Testcontainers (make test-integration)
           /---------------\
          /    Unit Tests   \    Many, fast, in-memory (make test-unit / test-race)
         /-------------------\
```

### 1. Fast Unit Tests
```bash
make test-unit
```
Runs pure in-memory tests across `internal/domain`, `internal/application`, and `pkg/jsonparser`. Takes less than 2 seconds.

### 2. Race-Detector Test Suite (Mandatory Before PR)
```bash
make test-race
```
Runs the full test suite with the Go race detector enabled:
```bash
CGO_ENABLED=1 CC=clang go test -v -race ./...
```
*Note: The race detector requires CGO and a C compiler (`clang`). This is configured by `make setup`.*

### 3. Integration Tests
```bash
make test-integration
```
Runs integration tests against real containerized services using **Testcontainers** (requires Docker running).

### 4. Consumer-Driven Contract Tests
```bash
make test-contract
```
Runs Pact contract verification for external API boundaries.

### 5. Full Test Suite
```bash
make test-all
```
Runs all unit, integration, and contract tests sequentially. For the
**canonical** pre-commit pipeline used by every harness and chat session, run
`make verify-all` instead: it adds the Docker preflight, uncached Testcontainers
run, race detector, strict linting, nilaway, the target gate, and SDD checks in
one command with a single exit status.

---

## 9. Phase 8: Pre-Commit & Gate Verification

Before committing changes or releasing an SDD task claim:

### Single-Command Pre-Commit Verification
```bash
make verify-all
```
This is the mandatory canonical command (see `AGENTS.md`). `make verify` remains
available as a lighter local shortcut (format + lint + race + SDD checks) but
does **not** satisfy task completion: it skips the Docker preflight and the
script-backed unit/integration/contract targets.
`make verify-all` runs `scripts/verify/all.sh`, which performs:
1. Docker daemon preflight (`docker info` must report a Server version) and
   `./scripts/dev/setup.sh --check` (report-only; installs nothing)
2. `./scripts/test/unit.sh`, `./scripts/test/integration.sh -- -count=1`
   (live, uncached Testcontainers), and `./scripts/test/contract.sh`
3. `CGO_ENABLED=1 CC=clang go test -race -count=1 ./...` (zero data races)
4. `make lint` (`fmt-check`, `gopls-check -severity=hint`, `golangci-lint`,
   `shellcheck`) and `make nilaway`
5. `./tasks/scripts/gate-check.sh <GATE>` (`GATE`, default `G4`) and SDD
   structural validation (`check-tasks.py`)

### Quality Gate Checks (Coverage Thresholds)
```bash
# Domain Layer Gate (Threshold: >= 90% statement coverage)
./tasks/scripts/gate-check.sh G2

# Application Layer Gate (Threshold: >= 85% statement coverage)
./tasks/scripts/gate-check.sh G3
```

### SDD Specification Validation
```bash
python3 tasks/scripts/check-tasks.py --format --graph --sdd --specs --events --codes --handlers --ports
```
Ensures task claims, packets, events, error codes, and handlers remain consistent with the architecture specification.

---

## 10. Complete Makefile Command Reference

| Command | Category | Purpose | Prerequisites |
| :--- | :--- | :--- | :--- |
| `make help` | Discovery | Lists all available targets with descriptions | None |
| `make setup` | Setup | Bootstraps Pixi, compilers, Go tools, and modules | `curl` or `wget` |
| `make deps` | Setup | Re-downloads modules and updates CLI dev tools | Pixi installed |
| `make dev-up` | Local Infra | Starts the selected `STACK` group (default `ha`) | Docker running |
| `make dev-down` | Local Infra | Stops local Docker dependency containers | Docker running |
| `make dev-logs` | Local Infra | Tails logs from local dependency containers | Docker running |
| `make migrate-up` | Database | Applies all pending migrations | `dev-up` / Postgres |
| `make migrate-down` | Database | Rolls back one migration step | `dev-up` / Postgres |
| `make migrate-create NAME=x`| Database | Generates a new migration SQL pair | Pixi / migrate CLI |
| `make generate` | Scaffolding | Regenerates mocks, protobuf, GraphQL, and OpenAPI | Dev tools installed |
| `make generate-mocks` | Scaffolding | Regenerates testify mocks for domain/application | `mockery` installed |
| `make fmt` | Hygiene | Formats code with `gofmt -s` and `goimports` | `goimports` on PATH |
| `make fmt-check` | Hygiene | Verifies formatting without modifying files | `goimports` on PATH |
| `make gopls-check` | Hygiene | Runs compiler diagnostics via `gopls check` | `gopls` on PATH |
| `make lint` | Hygiene | Strict lint (`fmt-check` + `gopls` + `golangci-lint` + `shellcheck`) | Linters on PATH |
| `make vet` | Hygiene | Runs standard `go vet ./...` | Go installed |
| `make build` | Build | Compiles all packages (checks build errors) | Go installed |
| `make build-all` | Build | Compiles 5 binaries into `bin/` | Go installed |
| `make test` | Testing | Alias for `make test-unit` | Go installed |
| `make test-unit` | Testing | Runs fast unit tests (domain + application) | Go installed |
| `make test-race` | Testing | Runs full test suite with `-race` detector | `CGO_ENABLED=1 CC=clang` |
| `make test-integration` | Testing | Runs tests against real Testcontainers | Docker running |
| `make test-contract` | Testing | Runs Pact contract tests | Docker / Pact |
| `make test-all` | Testing | Runs unit + integration + contract tests | Docker running |
| `make verify` | CI / Pre-Commit | Lighter local shortcut (`fmt` + `lint` + `test-race` + `sdd`) | All tools ready |
| `make verify-all` | CI / Pre-Commit | **Canonical** verification: Docker preflight, all test targets, race, lint, nilaway, gate, SDD | Docker daemon + all tools |
| `make clean` | Cleanup | Deletes `bin/`, `coverage/`, and temporary files | None |

---

## 11. Troubleshooting & FAQs

### Q: Why does `make test-race` fail with `cgo: C compiler "cc" not found`?
**A:** The race detector requires a C compiler (`clang`). Run `make setup` to install `clang` via Pixi, and ensure `export PATH="$HOME/.pixi/bin:$PATH"` is loaded in your shell. You can also run:
```bash
go env -w CGO_ENABLED=1 CC=clang
```

### Q: Why does `make lint` report unformatted files or bad imports?
**A:** Run `make fmt` before running `make lint`. `make fmt` automatically runs both `gofmt -s` (simplifying syntax) and `goimports -local github.com/kadekutama/go-template` (organizing imports).

### Q: Does running `make setup` interfere with my system or other editors (e.g. Zed)?
**A:** No. Pixi installs packages exclusively under `~/.pixi/` and links developer binaries into `~/.pixi/bin`. It does not modify system packages, `/usr/local`, or external editor configurations.

### Q: How do I run Docker from Pixi (for Testcontainers suites)?
**A:** Pixi provides the Docker **client only** (`docker-cli`, `docker-compose` → `~/.pixi/bin/docker`, `~/.pixi/bin/docker-compose`). The **daemon** comes from the host. Every shell (including agent/non-interactive shells) needs:
```bash
export PATH="$HOME/.pixi/bin:$PATH"
docker info   # must show a Server section; client-only output means no daemon
```
If the daemon is unreachable, start one engine first: Rancher Desktop / Docker Desktop with WSL integration enabled, native `sudo systemctl start docker` (or `sudo dockerd`), or point at a remote engine via `export DOCKER_HOST=tcp://<host>:2375`. `./scripts/dev/setup.sh --check` reports client binaries and daemon reachability separately, and a failed `docker-cli`/`docker-compose` install warns instead of aborting the rest of the toolchain setup.

### Q: Why do Testcontainers tests skip (or once panicked with no daemon)?
**A:** Container-gated suites skip cleanly without a daemon via `test/testcontainers.SkipIfNoDocker` (probes `docker info`, honors `TESTCONTAINERS_SKIP=1`). Two past pitfalls are fixed in-tree: the helper no longer lets `testcontainers-go` panic on daemon detection, and PostgreSQL readiness uses SQL-level `wait.ForSQL` (TCP-accept fires while Postgres is still starting, `57P03`). Profiles: `TESTCONTAINERS_PROFILE=ci` shortens startup bounds for runners. Without a daemon, `go test -race ./...` stays green; with one, `make test-integration` proves the live paths.
