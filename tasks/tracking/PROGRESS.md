# Progress Dashboard (single source of truth for progress)

**Last updated:** 2026-10-28
**How to update:** flip task `**Status:**` in the epic file, then tick the box here.
Run `python3 tasks/scripts/check-tasks.py` to verify consistency.

## Epics

| Epic | Title | SP | Done | Status | Gate |
|------|-------|----|------|--------|------|
| E00 | Foundation & repo bootstrap | 14 | 14/14 | completed | G1 |
| E01 | Platform core (fx, config, logging, tracing, kernel, resilience) | 17 | 17/17 | completed | G1 |
| E02 | Ledger domain core | 30 | 30/30 | completed | G2 |
| E03 | Money-movement domain | 37 | 37/37 | completed | G2 |
| E04 | Compliance domain | 16 | 16/16 | completed | G2 |
| E05 | Tenancy domain | 11 | 11/11 | completed | G2 |
| E06 | Application layer | 48 | 48/48 | completed | G3 |
| E07 | Persistence adapters | 34 | 34/34 | completed | G4 |
| E07.1 | Distributed persistence (Citus, Patroni, CloudNativePG, etcd) | 24 | 24/24 | completed | G4 |
| E08 | Cache + messaging adapters | 25 | 25/25 | completed | G4 |
| E09 | Identity + security adapters | 22 | 22/22 | completed | G4 |
| E09.1 | Scheduler + egress resilience (gocron v2, secure read-only UI, egress limiter, single-flight, casbin v3) | 20 | 20/20 | completed | G4 |
| E09.2 | DX, static safety, DI validation & continuous profiling (samber/lo, fxtest, nilaway, pyroscope-go) | 16 | 16/16 | completed | G4 |
| E09.3 | Log delivery, dependency & test-harness maintenance (Go 1.27.4 pin refresh, rotating file logs, NATS readiness) | 10 | 10/10 | completed | G4 |
| E10 | Platform integrations | 17 | 13/17 | in_progress | G4 |
| E11 | REST API | 43 | 0/43 | pending | G5 |
| E12 | gRPC API | 16 | 0/16 | pending | G5 |
| E13 | GraphQL API | 18 | 0/18 | pending | G5 |
| E14 | Workers (cron + consumer) | 17 | 0/17 | pending | G5 |
| E15 | Observability + resilience | 21 | 0/21 | pending | G6 |
| E16 | Verification (contract, perf, chaos) | 14 | 0/14 | pending | G7 |
| E17 | Delivery (CI/CD, images, K8s) | 19 | 3/19 | in_progress | G7 |
| E18 | Docs + DX | 32 | 11/32 | in_progress | G8 |
| E19 | Hardening + release | 16 | 0/16 | pending | G8 |

**Total:** 348/537 SP completed.

## Task checklists (tick as epic files flip to completed)

### E00 — Foundation
- [x] E00-T00 repository boundary + Git baseline
- [x] E00-T01 Go module + folders
- [x] E00-T02 Makefile
- [x] E00-T03 golangci-lint
- [x] E00-T04 hot-reload + dev scripts
- [x] E00-T05 minimal CI + dependency automation
- [x] E00-T06 docs skeleton
- [x] E00-T07 scripts package
- [x] E00-T08 harness-neutral SDD control plane

### E01 — Platform core
- [x] E01-T01 go.mod versions
- [x] E01-T02 fx registry
- [x] E01-T03 koanf config
- [x] E01-T04 logging port + zerolog (ADR-012)
- [x] E01-T05 tracing port + OTel
- [x] E01-T06 kernel (errors/i18n/pagination/shutdown/safe/clock/UUIDv7)
- [x] E01-T07 JSON codec wrapper (Sonic, ADR-012)
- [x] E01-T08 resilience primitives (breaker/timeout/retry)

### E02 — Ledger domain
- [x] E02-T01 domain event + specification primitives
- [x] E02-T02 Money/Currency/IDs
- [x] E02-T03 Account aggregate
- [x] E02-T04 Posting + Entry + Hold
- [x] E02-T05 Journal/Period/sub-ledgers
- [x] E02-T06 domain events catalog
- [x] E02-T07 specifications catalog
- [x] E02-T08 repository ports
- [x] E02-T09 domain test suite (G2)

### E03 — Money movement
- [x] E03-T01 transfers (immediate/scheduled/recurring/bulk/templates)
- [x] E03-T02 refunds
- [x] E03-T03 payouts + settlement
- [x] E03-T04 fees + interest
- [x] E03-T05 FX + gain/loss
- [x] E03-T06 methods/settlement/returns/linking
- [x] E03-T07 disputes (evidence/representment/fees)
- [x] E03-T08 auth-capture/descriptors/SCA
- [x] E03-T09 platform split (destination charges)
- [x] E03-T10 top-ups
- [x] E03-T11 payout eligibility + negative-balance recovery

### E04 — Compliance
- [x] E04-T01 matching + break taxonomy
- [x] E04-T02 resolution + SoD approvals
- [x] E04-T03 period-close rules
- [x] E04-T04 GDPR erasure + portability
- [x] E04-T05 AML hooks + regulatory reports

### E05 — Tenancy
- [x] E05-T01 tenant + onboarding
- [x] E05-T02 hierarchies + consolidation
- [x] E05-T03 isolation contract + ADR-004
- [x] E05-T04 tenancy unit tests

### E06 — Application
- [x] E06-T01 handler plumbing
- [x] E06-T02 account + tenant handlers
- [x] E06-T03 transaction + transfer handlers
- [x] E06-T04 payment + refund + payout handlers
- [x] E06-T05 recon + period + report + compliance handlers
- [x] E06-T06 core ledger integrity ports
- [x] E06-T07 sagas
- [x] E06-T08 app test suite (G3)
- [x] E06-T09 extended reporting
- [x] E06-T10 metering + billing export
- [x] E06-T11 dispute handlers
- [x] E06-T12 extended workflow + adapter ports
- [x] E06-T13 core posting + strong-balance use cases
- [x] E06-T14 UUID identity application port (flows + aliases)
- [x] E06-T15 remove entity pre-mint across flows

### E07 — Persistence
- [x] E07-T01 ledger-core schema + posting transaction
- [x] E07-T02 RLS
- [x] E07-T03 outbox
- [x] E07-T04 seed data
- [x] E07-T05 backup/restore scripts
- [x] E07-T06 integration tests (G4 slice)
- [x] E07-T07 read replicas
- [x] E07-T08 residency routing
- [x] E07-T09 shared Testcontainers harness + fixtures
- [x] E07-T10 workflow/tenancy/reconciliation schema

### E07.1 — Distributed persistence
- [x] E07.1-T01 Migration framework evolution (Goose v3 + Atlas) & Citus distribution
- [x] E07.1-T02 Multi-Node Citus + Patroni + etcd HA cluster topology
- [x] E07.1-T03 CloudNativePG (CNPG) Kubernetes deployment manifests
- [x] E07.1-T04 etcd coordination adapter (dynamic config + worker election)
- [x] E07.1-T05 Multi-node Citus integration test suite
- [x] E07.1-T06 UUIDv7 composite identity re-baseline (persistence)

### E08 — Cache + messaging
- [x] E08-T01 Otter L1 + Valkey L2 hybrid cache
- [x] E08-T02 Redlock
- [x] E08-T03 Redpanda + NATS Core topology
- [x] E08-T04 publisher + idempotent consumer
- [x] E08-T05 webhook dispatcher
- [x] E08-T06 integration tests (G4 slice)
- [x] E08-T07 rate limiter impl
- [x] E08-T08 stabilize the lock renewal test

### E09 — Identity + security
- [x] E09-T01 JWT
- [x] E09-T02 OAuth2/OIDC
- [x] E09-T03 Casbin
- [x] E09-T04 API keys
- [x] E09-T05 OpenBao
- [x] E09-T06 envelope crypto + PII
- [x] E09-T07 audit logger

### E09.1 — Scheduler + egress resilience
- [x] E09.1-T01 gocron v2 upgrade + E14 realignment
- [x] E09.1-T02 gocron-ui secure internal ops surface
- [x] E09.1-T03 distributed egress limiter over Valkey
- [x] E09.1-T04 local single-flight for cacheable reads
- [x] E09.1-T05 G4 integration + verification slice
- [x] E09.1-T06 casbin v2 to v3 upgrade

### E09.2 — DX, static safety, DI validation & continuous profiling
- [x] E09.2-T01 pure generic collection helpers (`samber/lo` v1.53.0) + guardrails + refactoring
- [x] E09.2-T02 DI graph validation (`fx.ValidateApp`) + `fxtest` standardization across all modules
- [x] E09.2-T03 interprocedural static nil-safety (`uber-go/nilaway`) + zero-finding remediation
- [x] E09.2-T04 continuous profiling adapter (`grafana/pyroscope-go` v1.4.3 + `otel-profiling-go` v0.7.0)

### E09.3 — Log delivery, dependency & test-harness maintenance
- [x] E09.3-T01 Go 1.27.3 refresh + environment-aware rotating log delivery
- [x] E09.3-T02 NATS testcontainer host-connect readiness
- [x] E09.3-T03 Go 1.27.4 pin refresh and dependency audit

### E10 — Integrations
- [x] E10-T01 feature flags
- [x] E10-T02 FX provider
- [x] E10-T03 payment processor + sandbox
- [x] E10-T04 statement parsers (camt.053/BAI2/CSV)
- [ ] E10-T05 SMTP/maildev
- [ ] E10-T06 provider tests (G4 slice)

### E11 — REST
- [ ] E11-T01 server core + lifecycle
- [ ] E11-T02 envelope/errors/pagination/filter
- [ ] E11-T03 accounts + tenants
- [ ] E11-T04 transactions + transfers + bulk
- [ ] E11-T05 payments + refunds + payouts
- [ ] E11-T06 recon + periods + reports
- [ ] E11-T07 webhooks mgmt
- [ ] E11-T08 OpenAPI generation
- [ ] E11-T09 integration + contract tests (G5 slice)
- [ ] E11-T10 ops endpoints (health/versioning)
- [ ] E11-T11 white-label (P2)
- [ ] E11-T12 dispute endpoints
- [ ] E11-T13 search endpoints
- [ ] E11-T14 restricted ledger pilot endpoints
- [ ] E11-T15 public middleware + transport hardening

### E12 — gRPC
- [ ] E12-T01 proto + buf
- [ ] E12-T02 server + interceptors + gateway
- [ ] E12-T03 service implementations
- [ ] E12-T04 integration tests (G5 slice)

### E13 — GraphQL
- [ ] E13-T01 schema + codegen
- [ ] E13-T02 resolvers + DataLoader
- [ ] E13-T03 subscriptions
- [ ] E13-T04 server + tests (G5 slice)
- [ ] E13-T05 aggregations

### E14 — Workers
- [ ] E14-T01 cron binary + leadership
- [ ] E14-T02 all 8 jobs
- [ ] E14-T03 consumer binary + DLQ ops
- [ ] E14-T04 worker tests (G5 slice)

### E15 — Observability
- [ ] E15-T01 OTel pipeline
- [ ] E15-T02 metrics/alerts/dashboards
- [ ] E15-T03 panic verification
- [ ] E15-T04 rate-limit verification
- [ ] E15-T05 HTTP/3 enablement
- [ ] E15-T06 breaker audit
- [ ] E15-T07 Pyroscope v2.4.0 stack + Tempo span-profile correlation + loopback pprof server

### E16 — Verification
- [ ] E16-T02 contract suite
- [ ] E16-T03 k6 suites
- [ ] E16-T04 litmus scenarios
- [ ] E16-T05 coverage bars

### E17 — Delivery
- [ ] E17-T01 full CI
- [ ] E17-T02 Dockerfiles
- [ ] E17-T03 compose variants
- [ ] E17-T04 K8s + ArgoCD
- [x] E17-T05 modularize existing Compose topology

### E18 — Docs + DX
- [ ] E18-T01 pending ADRs
- [ ] E18-T02 layer docs
- [ ] E18-T03 API docs publishing
- [ ] E18-T04 runbooks
- [ ] E18-T05 SDKs + sandbox + onboarding
- [x] E18-T06 durable review records
- [x] E18-T07 review hardening (prompt-validator alignment)
- [x] E18-T08 validator precision + handbook coverage
- [x] E18-T09 reviewer frontmatter + least-privilege permissions
- [x] E18-T10 reviewer persistence checklist
- [x] E18-T11 review feedback loop + owner override
- [x] E18-T12 AGENTS.md review-response duty
- [x] E18-T13 shared review file + section ownership
- [ ] E18-T14 hardens cross-harness profiles, audits test assertions, and enables full golangci-lint/gopls modernization diagnostics

### E19 — Hardening + release
- [ ] E19-T01 security sign-off
- [ ] E19-T02 SBOM + licenses
- [ ] E19-T03 perf tuning + baselines
- [ ] E19-T04 DR drills + NFR sign-off + checklist
- [ ] E19-T05 offline `google/pprof` CLI + `graphviz` + Go 1.27 PGO (`default.pgo`) pipeline

## Gates

| Gate | Status | Promotes capability for |
|------|--------|-------------------------|
| G1 | completed | E02 |
| G2 | pending | E06 |
| G3 | completed | E07–E10 |
| G4 | pending | E11–E14 |
| G5 | pending | E15 |
| G6 | pending | E16 |
| G7 | pending | E17–E19 |
| G8 | pending | release |

Details: `tasks/tracking/GATES.md`.
