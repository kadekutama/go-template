# Epic E08: Cache + Messaging Adapters

**Status:** completed
**Story Points:** 25
**Phase:** 5 (parallel with E09, E10, E07.1)
**Dependencies:** E06 (ports), E07.1 (distributed persistence), E05-T03 (key/subject conventions)
**SDD Gate:** G4
**Design refs:** `SPEC.md §7.3`, `SPEC.md §7.5`, `docs/architecture/ADR-014-dual-broker-messaging-redpanda-nats.md`, `docs/architecture/ADR-015-l1-cache-otter.md`, `docs/money-flow.md §7`, `docs/data-flow.md §2`, `docs/domain-events.md §4–§5, §7`, `docs/user-journeys.md §2.2` (Redlock)

> Why a separate epic: cache correctness (invalidation, TTLs) and messaging
> reliability (topology, DLQ, idempotency, webhooks) are the two async-safety
> pillars — grouping them keeps every delivery guarantee in one reviewable place.

## Tasks

### E08-T01: Otter L1 + Valkey L2 + hybrid cache
**Status:** completed
**Background:** Cache-aside with post-commit invalidation (`SPEC.md §7.3`,
`docs/architecture/ADR-015-l1-cache-otter.md`, money-flow §7). Client
library is `github.com/maypok86/otter` v2.3.0 and `go-redis` v9.22.0 against
Valkey 9.1.2.
**Files:**
- Create: `internal/infrastructure/cache/local/otter.go`,
  `internal/infrastructure/cache/valkey/client.go`,
  `internal/infrastructure/cache/hybrid/cache.go` (implements `Cache` port)
**Steps:**
1. Otter v2.3.0 (adaptive W-TinyLFU eviction, native Go generics, per-key TTL, cost tracking).
2. go-redis client: pool sizing, timeouts, TLS optional; Valkey 9.1.2 Sentinel/Cluster compat verified.
3. Hybrid: L1→L2→loader fallback; populate cache after a read miss; invalidate
   both layers only after the authoritative database commit; per-kind TTLs
   (display balances 1m/5m with cursor/as-of, configs 5m/30m,
   FX 1h, completed idempotency-response hints 24h, rate-limit 1m).
   Cache values never authorize spending or establish uniqueness.
4. Key builders from E05-T03 (never hand-concatenate keys in callers).
5. Implements: `Cache` port (contract: E06-T12).
**Acceptance Criteria:**
- [ ] L1 hit <1ms, L2 hit <5ms in benchmark test (documents money-flow §7 claims).
- [ ] Write invalidates both layers (stale-read test).
- [ ] No `redis.call`-style Lua outside the rate-limit script (review).
**Story Points:** 5
**Depends On:** E06-T12, E05-T03, E07.1-T01
**Related Docs:** `SPEC.md §7.3`, `docs/architecture/ADR-015-l1-cache-otter.md`, `docs/money-flow.md §7`, `docs/data-flow.md §2`
**SDD Gate:** G4

---

### E08-T02: Distributed locks (Redlock over Valkey, coordination only)
**Status:** completed
**Background:** Scheduler/reconciliation coordination and duplicate-work suppression.
PostgreSQL locking/uniqueness remains the money-safety boundary.
**Files:**
- Create: `internal/infrastructure/lock/{redlock.go,guard.go}`
**Steps:**
1. Redlock acquire (TTL 30s default), auto-renewal while held, release on
   completion/failure. Never use the lock as the source of funds, idempotency,
   or uniqueness; database constraints remain authoritative.
2. `WithLock(ctx, key, ttl, fencingToken, fn)` guard used by cron/reconciliation;
   protected durable writes validate lease/fencing or an idempotent run key.
3. Lock-contention metric + `CONCURRENT_TRANSFER`-style typed errors.
4. Implements: `Locker` port (contract: E06-T12).
**Acceptance Criteria:**
- [ ] Two contenders may retry, but one durable run/effect key commits (Testcontainers concurrency test).
- [ ] Valkey loss/expiry cannot duplicate a posting or permit overspend.
**Story Points:** 3
**Depends On:** E08-T01
**Related Docs:** `docs/user-journeys.md §2.2–§2.3`, `docs/api-contracts.md §4` (CONCURRENT_TRANSFER), `docs/money-flow.md §8`
**SDD Gate:** G4

---

### E08-T03: Redpanda + NATS Core topology (streams, topics, subjects, DLQ)
**Status:** completed
**Background:** Dual-broker messaging topology per `docs/architecture/ADR-014-dual-broker-messaging-redpanda-nats.md`:
Redpanda v26.2 for durable financial log + NATS Core v2.14.6 for real-time edge fanout.
**Files:**
- Create: `internal/infrastructure/messaging/redpanda/{topics.go,client.go,producer.go,module.go}`,
  `internal/infrastructure/messaging/nats/{publisher.go,subjects.go,module.go}`,
  `deployments/redpanda/`, `deployments/nats/`
**Steps:**
1. Provision Redpanda topics for `ledger.events`, `outbox.facts`, `webhook.jobs`,
   and `audit.streams` with partition keying on `tenant_id:account_id`.
2. Configure NATS Core subject hierarchies `ledger.{tenant}.{event_type}` (e.g.
   `ledger.{tenant}.account.balance.changed.v1`) for
   in-memory edge WebSocket broadcasting (<5µs routing).
3. Consumer groups: webhook-dispatcher, analytics-pipeline, audit-logger,
   reconciliation-engine (ack policy, retries, DLQ each).
4. TLS + SASL/SCRAM auth for Redpanda; TLS + nkeys for NATS Core.
5. Implements: topology backing `EventPublisher`, `EventConsumer`, and `NotificationPublisher` ports (contract: E06-T12).
   Precedence note (resolved 2026-09-22 audit): E06-T12 defines `EventPublisher`, `MessageConsumer`, `Notifier`, and `WebhookDispatcher`; no `NotificationPublisher` port exists, so the epic's original wording is corrected here — no such port is implemented or required. The edge is consumed via `nats.Publisher` (transport + `PublishEvent` subject bridge); the port owner (E06) or its first real consumer (E11 WebSocket bridge) must add/alias a port if one is ever needed.
**Acceptance Criteria:**
- [ ] `check-tasks.py --subjects` confirms every domain event has a stream/topic+subject.
- [ ] DLQ receives poison messages after max delivers (integration test).
**Story Points:** 4
**Depends On:** E06-T12, E05-T03, E07.1-T01
**Related Docs:** `SPEC.md §7.5`, `docs/architecture/ADR-014-dual-broker-messaging-redpanda-nats.md`, `docs/domain-events.md §4–§5`, `docs/data-flow.md §2`
**SDD Gate:** G4

---

### E08-T04: Publisher (outbox-driven) + idempotent consumer framework
**Status:** completed
**Background:** Outbox poller publishes to Redpanda; idempotent consumer dedupes
with PostgreSQL inbox; real-time updates bridge to NATS Core for active WebSockets.
**Files:**
- Create: `internal/infrastructure/messaging/redpanda/publisher/redpanda.go`,
  `internal/infrastructure/messaging/redpanda/consumer/{framework.go,idempotent.go,dlq.go}`,
  `internal/infrastructure/messaging/nats/publisher.go` (`PublishEvent`)
**Steps:**
1. Publisher: encode through `pkg/jsonparser`, headers, partition on `tenant_id:account_id`,
   called by E07 outbox poller.
2. Consumer framework: validate envelope/schema → open transaction → insert
   `(consumer,event_id)` inbox receipt → handler side effects → commit → ack.
   Duplicate receipt skips effects and acks; failure rolls back, retries, then DLQ.
3. Real-time edge bridge: publishes delta notification to NATS Core for active WebSockets.
4. Trace propagation both directions (E01-T05 helpers).
5. Implements: `EventPublisher` + consumer `MessageHandler` ports (contract: E06-T12).
**Acceptance Criteria:**
- [ ] Duplicate delivery executes handler once (kill+redeliver test).
- [ ] Trace ID survives HTTP→Redpanda→consumer→DB (assert in test via headers).
**Story Points:** 4
**Depends On:** E08-T03, E07-T03
**Related Docs:** `docs/domain-events.md §4–§5, §7`, `docs/data-flow.md §2`, `docs/architecture/ADR-014-dual-broker-messaging-redpanda-nats.md`
**SDD Gate:** G4

---

### E08-T05: Webhook dispatcher consumer
**Status:** completed
**Background:** Delivers all 24+ webhook types (api-contracts §10) to merchant
endpoints with HMAC signatures and retry schedule over Redpanda.
**Files:**
- Create: `internal/infrastructure/messaging/redpanda/consumer/webhook_dispatcher.go`,
  `internal/infrastructure/webhook/{signer.go,registry.go,retry.go}`
**Steps:**
1. Endpoint registry (CRUD backing the webhook-mgmt API in E11): URL, events[], secret, retry policy.
2. Signer: HMAC over `timestamp + "." + raw_body`, `v1=` signature values,
   timestamp tolerance, key ID, constant-time verification, dual-secret rotation.
3. Retry: 1m → 5m → 15m → 1h → 6h → 24h → 48h (7 attempts, ~72h horizon), then DLQ; per-endpoint circuit breaking.
4. Implements: `EventConsumer` port for the delivery group (contract: E06-T12); reads endpoint config via `WebhookSubscriptionRepository`.
**Acceptance Criteria:**
- [ ] Signature verification/replay-tolerance example in api-contracts §11 passes; old/new keys overlap during rotation.
- [ ] Failing endpoint doesn't block other events (isolation test).
**Story Points:** 3
**Depends On:** E08-T04
**Related Docs:** `docs/api-contracts.md §10–§11`, `docs/user-journeys.md §2.1`, `docs/architecture/ADR-014-dual-broker-messaging-redpanda-nats.md`
**SDD Gate:** G4

---

### E08-T06: Cache + messaging integration tests (G4 slice)
**Status:** completed
**Background:** G4 evidence for this adapter family.
**Files:**
- Create: `test/integration/cache/...`, `test/integration/messaging/...`
**Steps:**
1. Cache: hit/miss/eviction/TTL/invalidation/concurrency via Testcontainers Valkey.
2. Messaging: publish/consume/groups/DLQ/idempotency/reconnect/TLS via Testcontainers Redpanda and NATS Core.
**Acceptance Criteria:**
- [ ] All green with `-race -count=3`.
**Story Points:** 2
**Depends On:** E08-T01, E08-T03, E08-T04, E07-T09
**Related Docs:** `SPEC.md §10.3`, `docs/architecture/ADR-014-dual-broker-messaging-redpanda-nats.md`, `docs/architecture/ADR-015-l1-cache-otter.md`
**SDD Gate:** G4

---

### E08-T07: Valkey token-bucket rate limiter (Lua + middleware)
**Status:** completed
**Background:** E11-T01 lists RateLimit in the middleware chain and E15-T04
verifies it, but no task built it. Token bucket per SPEC §9.4, atomic via Lua.
**Files:**
- Create: `internal/infrastructure/cache/valkey/{ratelimiter.go,ratelimit.lua}`
**Steps:**
1. Lua script: atomic check-and-decrement per key (`ratelimit:{dimension}:{id}`),
   dimensions ip/user/tenant/key/endpoint, per-tenant overrides from config.
2. The adapter implements the `RateLimiter` application port from E06-T12 and
   returns the remaining budget/reset time; it does not know HTTP envelopes or
   headers.
3. Emits `ratelimit.allowed/denied` metrics hooks for E15-T02.
**Acceptance Criteria:**
- [ ] Burst test: sustained over-limit traffic never exceeds budget by >5% (Testcontainers Valkey).
- [ ] Script is the only `redis.call` Lua in the repo besides this file (review guard).
**Story Points:** 3
**Depends On:** E08-T01
**Related Docs:** `SPEC.md §9.4`, `docs/api-contracts.md §2, §12`, `docs/fintech-ledger-features.md §10`
**SDD Gate:** G4

---

### E08-T08: Stabilize the lock renewal test
**Status:** completed
**Background:** A scheduler-sensitive assertion failed the E17-T05 canonical baseline.
**Files:**
- Modify: `internal/infrastructure/lock/redlock_test.go` (`TestWithLockLifecycle` only).
**Steps:**
1. Synchronize with repeated refreshes instead of sleeping in the test.
2. Verify repeated race runs, a missing-refresh failure, and the canonical baseline.
**Acceptance Criteria:**
- [x] The test detects missing refreshes without timing-dependent success.
- [x] No production behavior changes; canonical verification and review pass.
**Story Points:** 1
**Depends On:** E08-T02
**Related Docs:** `tasks/specs/E08-T08.md`, `tasks/evidence/E17-T05.md`
**SDD Gate:** G4

## Acceptance Criteria

- [x] E08-T01 … E08-T07 all `completed` (count 24 SP in `tasks/tracking/PROGRESS.md`)
- [x] Hit-rate benchmarks recorded (L1 <1ms, L2 <5ms targets; informational on shared CI, logged in T06)
- [x] Every domain event routable (`check-tasks.py --subjects`); webhook signatures verify against docs
- [ ] SDD gate G4 checks pass — `tasks/tracking/GATES.md#G4` (pending E09–E10 slices)
