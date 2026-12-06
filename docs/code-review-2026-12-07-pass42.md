# Code review — whole codebase, forty-second pass (2026-12-07)

**Scope:** the whole repository at `1015fd4`. This pass covered:
- `core/utils/` (distance, masking, rate limiter, tokens). Pass 41's doc listed it in scope, but that pass did not actually review it, so it is reviewed here;
- `core/seed/`: the boot-time seeders. The production path is `SeedCatalog`, `SeedFirstAdmin`, `SeedSystemSettings` and `SeedCourseCategories`; the rest are demo-only.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Production boot | After the super admin renames the `admin` account, every restart either fails to boot or re-creates `admin` with the bootstrap password | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old `seed.go`, both new tests fail:
  - with `SEED_ADMIN_PASSWORD` unset, boot was refused although a super admin existed;
  - a failed read of `users` was taken for an empty table.

---

## 1. Renaming the first admin breaks the next boot

- **File:** [core/seed/seed.go](../core/seed/seed.go) (`SeedFirstAdmin`)
- **Problem:**
  - On a production install (`SEED_DEMO` off), every boot checks whether the bootstrap super admin exists. It looked only for the username `admin`.
  - A super admin may edit their own account, username included (`UpdateEmployee` allows `user.ID == userID`).
  - A failed read counted as "no admin" too.
- **Failure scenario:**
  1. The owner signs in as `admin` and renames the account to `andi`.
  2. On the next restart (a deploy, a node drain), `admin` is not found.
  3. If `SEED_ADMIN_PASSWORD` has been removed, as the function's own comment says it may be, startup returns an error and the pod crash-loops.
  4. If it is still set, a second super admin `admin` is created with the old bootstrap password. Everyone believes that account no longer exists.
- **Fix:**
  - Seeding is skipped once **any** super admin exists, or a user named `admin` exists.
  - A failed read is returned as an error, and nothing is created.
- **Tests:**
  - `TestPass42FirstAdminRespectsARenamedSuperAdmin`
  - `TestPass42FirstAdminReadFailureIsAnError`

---

## Reviewed with no finding

- **`utils`:**
  - the haversine distance;
  - the per-key rate limiter: windowed, pruned, and safe under its mutex;
  - student tokens: `crypto/rand`, URL-safe, fixed length.
- **`SeedCourseCategories`** is insert-only. A manager's edits to a category's icon, tagline, sort order or quota unit survive a restart. Category names used by courses but missing from the master are adopted with hours as the unit.
- **`seedContentFile`** moves each identity sequence past the ids it inserted, so the next row created on the dashboard does not collide with id 1.
- **`SeedSystemSettings`** never overwrites a stored value.

## Noted, not changed

- **The catalogue can come back:**
  - `SeedCatalog` seeds `courses` and `mechanisms` whenever both are empty.
  - A manager who deletes the whole sample catalogue to start fresh gets it back at the next restart, unless they have added their own rows first.
  - Fixing this needs a "seeded once" marker that outlives the rows, which is a schema decision. It is also Postgres-only code that the sqlite suite cannot exercise.
- **`MaskName` shows a short first name whole:** a first name of three letters or fewer is shown in full.
- **Demo seeders rely on row order:**
  - `SeedDefaultOfficeAssignment` and `SeedEmployees` index offices by their position in an unordered `Find`.
  - On Postgres, that order is not guaranteed.
  - This affects demo data only.
