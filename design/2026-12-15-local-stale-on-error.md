# Recover a process-local value after a source error

- **Status:** Proposed
- **Issue:** None for local recovery. Related: [#117](https://github.com/lan17/DialCache/issues/117), [#144](https://github.com/lan17/DialCache/issues/144), [#28](https://github.com/lan17/DialCache/issues/28).
- **Pull requests:** Pending the draft that opens with this record.
- **Baseline:** `main` at `995c6294fe8ea380fd74c8502b3753362b25a338`
- **Supersedes:** None. The remote recovery rules in #117 still apply to Redis.

## Context

Today an expired local entry cannot help a caller when the source fails.
Recovery requires a remote TTL and a retained Redis frame. A local-only
operation should be able to opt in without adding Redis. A caller that uses
both layers may want different age limits for each.

The [configuration proposal](https://github.com/lan17/DialCache/issues/144#issuecomment-5467117135)
groups policy by layer. Recovery would become common to both layers. This
record compares ways to configure it without moving unrelated settings.
Every choice below is open.

## Proposal

```ts
// Local only. No remote adapter required.
new DialCacheKeyConfig({
  ttlSec: { local: 5 },
  staleOnErrorMaxAgeSec: { local: 30 },
});

// Each maximum is a total age, not time added to the TTL.
new DialCacheKeyConfig({
  ttlSec: { local: 5, remote: 60 },
  staleOnErrorMaxAgeSec: { local: 30, remote: 300 },
});
```

At 5 seconds the local value stops being a hit. A fresh remote hit or a
successful source read wins. If the source fails with an eligible error,
the local-only example may return its original value at 29 seconds, never
at 30. A failure at 29 seconds does not extend the limit.

The map is the proposed TypeScript and shared JSON shape. Python takes
`stale_on_error_max_age_sec={"local": 30, "remote": 300}`. As with TTLs,
Go and Rust expose named settings: Go `LocalStaleOnErrorMaxAge` and
`RemoteStaleOnErrorMaxAge` as optional durations, Rust
`local_stale_on_error_max_age_sec` and `remote_stale_on_error_max_age_sec`
as optional whole seconds with matching builders. The compatibility choice
below also covers today's single numeric input and native equivalents.

## Out of scope

No new request-local TTL, background refresh, cross-process invalidation,
Redis read, wire format, release or consumer change. The wider policy
migration in #144 and the local invalidation API in
[#150](https://github.com/lan17/DialCache/issues/150) remain separate.

## Contract and model changes

- Extend C09 to separate insertion-time local freshness from retention. Keep
  one bounded LRU (C08, C10). Extend C16–C18 and C21 for independent age
  settings and runtime policy. Preserve the remote clock and expiry in C22.
- Extend C40–C45 to cover retained local values, their eligibility, precedence
  and exact return-time check. Preserve source timeouts (C46), tracked fill
  and watermark rules (C31–C36), and request memoization (C07, C12).
  Extend C57 for local recovery age. Keep C58's source failure visible.
- Extend the Quint local storage and recovery rules and the `local-clock`
  and `recovery` profiles. Model the overlap of both candidates, not only
  the two layers in isolation. Export regressions for exact TTL and maximum,
  expiry during the source call or remote decode, replacement, eviction,
  disabled and overridden policy, tracked keys, both candidate orders,
  denial and source success. Include coalesced and independent callers.
- Require witnesses and challenges for serving too early, too late, from a
  disabled layer or after denial, and for renewing stale data. Replay the
  same histories in each port. Keep container mechanics, native types and
  timer precision in native tests; none may change the portable outcome.

## Decisions

### D1. How does a caller specify the two limits?

- **Choice:** Use a layer map for `staleOnErrorMaxAgeSec`, like `ttlSec` and
  `ramp`. The error classifier remains application code. D2 decides whether
  to continue accepting numbers.
- **Status:** Open
- **Rejected:**
  - Add `localStaleOnErrorMaxAgeSec` beside the existing remote-only number.
    This minimizes migration but leaves only one of the two names explicit.
  - Move all policy under `local` and `remote` as in #144. This groups
    related settings well, but changes every TTL and ramp caller to add one
    capability. Moving only recovery there would split each layer's ages
    across two conventions.
  - Use a single maximum for both. A caller using both layers cannot opt in
    independently, and an existing remote setting could enable local reuse.

### D2. What does an existing number mean?

- **Choice:** Preserve the numeric input as a complete remote-only policy.
  Expand `n` to `{ local: 0, remote: n }` **before** merging. Thus `0`
  disables both, and a legacy remote override never activates or inherits
  local recovery. A map is sparse: `{ remote: 0 }` changes only remote.
  Keep existing Go and Rust scalar inputs with that same meaning. Reject
  simultaneous scalar and per-layer inputs in one native policy rather than
  invent a precedence. Use the normal invalid-policy rule for runtime input.
- **Status:** Open
- **Rejected:**
  - Accept only maps. Simpler to implement, but existing numbers must become
    `{ remote: n }` and old readers do not understand a map. This requires
    an explicit breaking-change decision and a mixed-version upgrade plan.
  - Treat every scalar as a remote leaf only. An old `0` override would no
    longer turn off all recovery when a new local default is present.

Existing configuration behavior and source compatibility are different.
Widening the TypeScript property can affect code that reads it as a number.
New Go fields can break unkeyed literals; new Rust fields can break exhaustive
struct literals. Check each public binding before implementation and present
any source break separately. Do not infer approval from accepting a map.

### D3. How do overrides and validation work?

- **Choice:** Off by default. Merge each map leaf separately over the
  operation defaults. An omitted leaf inherits; zero disables it. A positive
  maximum requires that layer's own positive TTL, strictly smaller, both
  whole seconds up to 31,536,000. Reject invalid static policy. An invalid
  runtime age leaf reports a configuration error and disables only that
  layer's recovery. A malformed container follows the existing invalid
  container rule. Disabled policy clears both limits. A bypassed layer
  supplies no candidate. Use one policy snapshot per admitted execution.
- **Status:** Open
- **Rejected:**
  - Replace the whole map on an override. Changing local would also discard
    the remote default, unlike the existing TTL and ramp rules.

### D4. Which clock and age count?

- **Choice:** Measure local age from insertion in whole monotonic milliseconds,
  including when a fresh remote hit filled local. Keep its insertion TTL.
  At the TTL it becomes a miss. Test the exclusive maximum at lookup and
  again immediately before returning the stale value. Redis still measures
  from frame creation. These are independent limits, not a bound on the
  age of the underlying data.
- **Status:** Open
- **Rejected:**
  - Use Redis wall time for local age. A local load has no Redis timestamp,
    and clock changes could extend local life. Adding time to the fresh TTL
    would also give the same setting two different meanings.

### D5. What survives local expiry and eviction?

- **Choice:** Keep the value in its existing LRU slot until its insertion
  maximum, or its TTL if recovery was off. Stale reads do not promote or
  renew it. Use the smaller of the stored maximum and the current call's
  maximum. A shorter policy restricts use without rewriting the entry; a
  longer policy cannot extend its stored life. Keep one reference per
  admitted execution. Eviction or replacement before lookup loses the old
  candidate; afterward it affects later lookups, not the captured reference.
  Capacity zero stores nothing.
- **Status:** Open
- **Rejected:**
  - Use a second cache or re-read the LRU on failure. The first adds another
    capacity budget; the second can return a different value. Retaining
    stale entries in the existing LRU can evict fresh ones sooner, and
    pending executions can keep evicted values alive until settlement.

### D6. Which errors authorize recovery?

- **Choice:** Reuse the existing synchronous classifier once per execution,
  operation over instance over timeout-only default. Preserve existing remote
  classification on remote-only paths. A participating local recovery policy
  can also authorize a check after source failure, even on a miss. Cache
  failure alone never authorizes recovery. Denial, classifier failure or no
  usable value preserves the original source error. A successful source
  result, including cached absence, always wins. Keep existing cancellation
  and late-result rules.
- **Status:** Open
- **Rejected:**
  - Add separate classifiers. The application judges a single source error;
    calling it twice could give conflicting answers.

### D7. Which value wins when both layers participate?

- **Choice:** Preserve fresh local → fresh remote → source order. After
  an eligible source failure, try the retained remote frame first, then
  an eligible local snapshot if remote is absent, too old, unreadable or
  unavailable. A failed initial remote read never supplies a remote
  candidate. A local candidate can stand alone without Redis. Do not
  re-read either cache. Coalesced callers share the result. No stale return
  writes either shared layer or starts shadow validation; request-local
  memoization keeps its existing scope.
- **Status:** Open
- **Rejected:**
  - Compare ages to select the newest. Local insertion time and remote
    creation time are not comparable. Local first could hide a valid remote
    recovery. Remote failure as a blanket veto would also disable independent
    local recovery during an outage.

### D8. Can a tracked key recover locally?

- **Choice:** No. Skip local stale retention and recovery for tracked keys,
  even when Redis is unavailable or bypassed. Keep fresh local hits and
  existing tracked Redis recovery unchanged. A remote watermark does not
  evict local entries. A local snapshot cannot prove that it passed a
  remote invalidation. Do not treat a fenced read as permission to serve it.
- **Status:** Open
- **Rejected:**
  - Allow all tracked local snapshots. That can serve a pre-invalidation
    value after Redis rejected it. Another watermark read would add an
    outage dependency and still require comparable version information.

### D9. How should callers observe recovery?

- **Choice:** Preserve one outcome per authorized check using the existing
  metrics. Report `served` and the winning layer's return-time age on success.
  Otherwise report `deserialization_error` if retained remote decode failed,
  `miss` otherwise. Keep ordinary miss and source failure diagnostics.
- **Status:** Open
- **Rejected:**
  - Count both attempts or add a required layer label. The former doubles
    some counts, the latter changes existing metric schemas. The trade-off
    is that the aggregate metric alone cannot identify the winning layer.

## Impact

The four policy bindings, local stores, read paths, native tests, replay
drivers and executed examples change together. Update the configuration,
recovery, observability and upgrade guides, package checks, formal contracts,
profiles, witnesses, mutation catalogs and generated evidence. Check migration
in both directions: an old reader must not receive map policy before it can
parse it. Redis keys, frames and watermark lifetimes do not change.

## Plan

1. Open the draft with this record only. Record each maintainer decision.
   Start implementation after acceptance.
2. Update the contracts and Quint models, then the TypeScript reference.
   Run the generated histories before implementing Go, Rust and Python
   against the same cases. Keep the ports in this change.
3. Work independently from `main`, not on top of pending changes. Recheck
   overlap before implementation and final validation: [exact-key deletion](https://github.com/lan17/DialCache/pull/219),
   [shadow work](https://github.com/lan17/DialCache/pull/250),
   [Go errors](https://github.com/lan17/DialCache/pull/288),
   [Rust lookup timing](https://github.com/lan17/DialCache/pull/279),
   [Python keys](https://github.com/lan17/DialCache/pull/293),
   [Python policy](https://github.com/lan17/DialCache/pull/294) and
   [formal guides](https://github.com/lan17/DialCache/pull/226).
   If any land first, integrate their changes and regenerate shared ledgers
   from the combined tree. Otherwise they follow this change.
4. Run each native suite, integration checks, shared replay and required
   audits. Record the lack of a Python mutation catalog. After the ordinary
   checks pass, request approval for Full verification of the final commit.

## Deviations

None.
