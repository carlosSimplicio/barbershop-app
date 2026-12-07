# Project review — 2026-12-07

Scope: `main` (at `c812585`) plus the unmerged `feature/public-appointment-creation`
branch, which holds the most important new logic. Code, schema, CI and docs were
read; the test suites were not run.

> Note: uncommitted schedule-block impact work from the appointment branch is in
> `stash@{0}` (14 files, about 600 lines). Make sure it isn't lost.

## Overall

Well-engineered codebase, well above typical for a solo or small-team SaaS:

- **Tenant isolation is built into the schema.** Foreign keys like
  `(client_id, establishment_id)` make cross-tenant references impossible at the
  database level, not just in application code.
- **Double-booking is blocked by PostgreSQL.** The
  `EXCLUDE USING gist ... WHERE state='scheduled'` constraint stops overlapping
  appointments for the same professional even if application code has a bug.
- **Booking creation is idempotent.** Operation key plus a request hash compared
  in constant time; locks always taken in the same order (user, then establishment).
- **Authentication is solid.** `__Secure-` cookies, HttpOnly, SameSite=Strict;
  every POST/PUT/DELETE must come from a trusted origin; protected routes are
  deny-by-default; a dummy password hash keeps login timing from revealing accounts.
- **Disciplined process.** Contract-first API with generated code checked in CI,
  exact version pinning, integration tests on real PostgreSQL. Tests are about
  60% of the Go code and about 45% of the frontend code.

## Strategic considerations

1. **The product's main value isn't built yet.** After 267 commits, about half the
   checklist is done (209 of 419 items). Appointments are just landing; the
   operational agenda, completion, finance, commissions and billing are still
   ahead. Recent `main` history has 20+ commits tuning the availability rate
   limiter — excellent, but polish on something no user exercises yet. Aim for a
   thin end-to-end slice (book → see agenda → complete → record payment) before
   more hardening.

2. **Billing comes too late.** It's phase 9 of 10 and the only revenue path. Even a
   manual "mark as paid" version earlier would allow charging pilot customers.

3. **The documentation has become a cost.** Docs total about 325 KB
   (`architecture.md` alone is 108 KB, lines averaging ~285 characters), and
   `AGENTS.md` requires every change to keep all of it in sync. This slows each
   feature, consumes much of an AI agent's context, and invites unnoticed drift.
   Consider:
   - splitting into short "current rules" pages per area;
   - moving detailed plans to `docs/plans/` and archiving them once done;
   - turning `local-validation-checklist.md` into automated tests where possible.

## Technical considerations (appointment branch)

4. **The audit table only fits one use case.** `appointment_state_changes.block_id`
   is `NOT NULL` and `changed_by` must reference a user. Client cancellations
   (clients aren't users), owner cancellations without a block, completion and
   no-show won't fit, forcing another migration. Design it now with:
   - a nullable `block_id`;
   - an actor type (client, user or system);
   - CHECK constraints on `previous_state` and `new_state`.

5. **Missing constraints and indexes on `appointments`:**
   - no `CHECK (price_cents >= 0)`, `duration_minutes > 0`, or check that
     `ends_at = starts_at + duration`;
   - no index on `(establishment_id, client_id)` or
     `(establishment_id, starts_at)`, needed by the phone lookup and the agenda.
     Only the exclusion index exists today.

6. **A retry after expiry can hide a booking that worked.** In
   `createAppointmentInTransaction`, a replayed operation key re-runs the access
   check; if the trial expired in between, the client gets an error for a booking
   that exists. Rate limiting also runs before the idempotency lookup, so a
   legitimate retry can get a 429. Return the stored confirmation without
   re-checking access, and exempt replays from the rate limit.

7. **The access check runs four times in one transaction.** Once the
   establishment lock is held, one check should suffice. Either document why each
   is needed or remove the extras.

8. **Every booking for a shop waits on one lock.**
   `LockEstablishmentOperationalWrite` serializes all bookings per shop. Fine at
   current scale, and the exclusion constraint already prevents double-booking.
   If the lock exists only for the operational-data marker and settings snapshot,
   write that down.

## Security and abuse

9. **Anyone can fill a shop's agenda with fake bookings.** Booking needs only name
   and phone (no OTP, by design), and the only limit is 10/min per IP. Brazilian
   mobile carriers widely use CGNAT, so a per-IP limit both blocks legitimate users
   and is easy to bypass. Consider (product decision → `product.md`):
   - a cap on active future bookings per phone per establishment;
   - a per-establishment velocity limit;
   - an owner tool to cancel bookings in bulk.

10. **CSRF protection relies on a hand-maintained list.** `middleware.go` keeps
    regexes duplicating the Gin routes. Origin check and SameSite=Strict cover the
    gap today, but a forgotten new mutation route silently loses the CSRF token
    check. Require the token on every unsafe method with explicit public
    exceptions, or use Gin route groups.

11. **No security headers.** Neither Caddy nor `next.config.ts` sets HSTS, a
    Content-Security-Policy or `frame-ancestors` — relevant for an authenticated
    panel handling personal data.

12. **`/testes` ships in production builds.** `(session)/testes` is labelled
    "temporary". Remove it or gate it behind an environment check.

## Operations

13. **No backups.** Documented and deliberate, but the largest real risk once a
    shop relies on its financial history. A nightly `pg_dump` plus an off-site copy
    of the logo volume is cheap. Do it before the first paying customer.

14. **Some tables grow forever.** The retention/cleanup job is unchecked, and the
    rate limiter writes to PostgreSQL on every public request. Rate-limit events,
    sessions and tokens tables will keep growing.

15. **PR checks are weaker than main-branch checks.** `unit-tests.yml` runs on PRs;
    `quality.yml` (lint, typecheck, format, generated-code drift, builds) runs only
    on push to `main`. Add at least the generated-code check, frontend typecheck
    and lint to the PR workflow.

16. **Housekeeping.** 18 local branches are already merged and can be deleted.

## Suggested priority

1. Fix items 4 and 6 before merging the appointment branch.
2. Make the PR checks stricter (15).
3. Decide on abuse limits (9).
4. Add backups and security headers (11, 13) before any real customer.
5. Trim the documentation process (3).
6. Steer toward the end-to-end slice and billing (1–2).
