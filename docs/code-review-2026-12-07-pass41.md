# Code review — whole codebase, forty-first pass (2026-12-07)

**Scope:** the whole repository at `b35fa71`. This pass covered:
- the gateway's WAHA client (`core/waha/`), which no earlier pass had reviewed;
- the settings it is built from (`core/handlers/whatsappconfig.go`): stored overrides over the environment, the "Uji koneksi" (test connection) probe, and the live-client swap;
- `core/utils/` (distance, masking, rate limiter, tokens).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | WhatsApp settings | A failed read of the stored settings is taken for "no row": a save then wipes the stored API key and HMAC key, and a reload repoints WhatsApp at the environment's host | ✅ Fixed |
| 2 | pre-existing | WAHA client | A host entered with a trailing slash sends every call to `//api/...`, which WAHA does not route | ✅ Fixed |
| 3 | pre-existing | WhatsApp settings | Host, keys and session name are not checked against their columns (255, 255, 64) | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old `whatsappconfig.go` and `waha/client.go`, all three new tests fail:
  - the save answered 200 with `apiKeySet: false`, pointed at the environment's host;
  - WAHA saw `//api/sessions`;
  - every over-long field was accepted.

---

## 1. A failed read wipes the stored secrets

- **File:** [core/handlers/whatsappconfig.go](../core/handlers/whatsappconfig.go) (`loadWAConfigRow`, `ReloadWAConfig`, `GetWhatsAppConfig`, `UpdateWhatsAppConfig`, `TestWhatsAppConfig`)
- **Problem:**
  - `loadWAConfigRow` discarded `First`'s error, so a failed read returned an empty row.
  - The settings form never receives the secrets, so it sends them blank, which means "unchanged". `applyWAConfigReq` keeps the stored value for a blank box. With the stored row read as empty, "unchanged" was empty, and `Save` wrote it.
  - `ReloadWAConfig` then rebuilt the live client from the environment alone. That client pointed at `WAHA_URL`, or `localhost:3000` without it, and carried no API key or HMAC key.
- **Failure scenario:**
  1. A manager renames the WAHA session while the database stutters on the first read.
  2. The save succeeds and writes the row back with an empty API key and HMAC key.
  3. Every send is refused by WAHA, and every webhook fails its signature check.
  4. Nothing on the screen says why, except that the API key box no longer shows a key as set.
- **Fix:**
  - `loadWAConfigRow` returns its error. No row at all is still "environment only".
  - Get, save and probe answer 500 "Gagal memuat pengaturan WhatsApp" (could not load the WhatsApp settings) and write nothing.
  - A reload that cannot read the row keeps the client that is already live. At boot, with nothing live yet, it uses the environment as before.
- **Test:** `TestPass41FailedReadDoesNotWipeStoredSecrets`
- **Also:** `setupWADB` now creates the config table, as the real schema does. Without it every reload in those tests was a failed read.

## 2. A trailing slash breaks every WhatsApp call

- **Files:**
  - [core/waha/client.go](../core/waha/client.go) (`New`)
  - [core/handlers/whatsappconfig.go](../core/handlers/whatsappconfig.go) (`normalizeWABaseURL`)
- **Problem:** the client builds `BaseURL + "/api/..."`. A host saved as `https://waha.example.com/`, as a browser's address bar copies it, made every call `//api/...`. URL validation accepted it, and WAHA's router does not match it.
- **Failure scenario:**
  1. Sends, status reads and the QR code all fail with 404.
  2. "Uji koneksi" (test connection) shows `waha GET /api/sessions: 404`, which does not point at the slash.
- **Fix:**
  - The settings save trims trailing slashes.
  - `waha.New` trims them too, which covers `WAHA_URL` and rows saved before this change.
  - `GetQR` also stops ignoring `http.NewRequest`'s error, which would have panicked on a malformed environment URL.
- **Test:** `TestPass41TrailingSlashIsNormalised`

## 3. Settings fields have no length limit

- **File:** [core/handlers/whatsappconfig.go](../core/handlers/whatsappconfig.go) (`validateWAConfig`)
- **Problem:**
  - `BaseURL`, `APIKey` and `HMACKey` are `size:255`, and `SessionName` is `size:64`. None was checked.
  - Postgres refused a longer value, and the manager read only "Gagal menyimpan pengaturan" (could not save the settings).
- **Fix:** each field is checked, with a reason.
- **Test:** `TestPass41ConfigFieldsFitTheirColumns`

---

## Reviewed with no finding

- **Key binding:** a stored API key is presented only to the host it was entered for, both on save and on the probe. Repointing the host without re-entering the key is refused.
- **The live client** is swapped under a lock with the config it came from, so a webhook mid-flight verifies against a consistent key.
- **`waha.NormalizePhone`** matches the gateway's `normalizeWhatsApp` rules for `00`, `0`, `62` and `620`.
- **`APIError`** bounds the error body it keeps to 2 KB.

## Noted, not changed

- "Uji koneksi" returns the probed host's error text, which includes up to 2 KB of its response body, to the manager. Since the host is the caller's choice, a manager can read the error pages of internal addresses this way. The endpoint is manager-only.
- `GetQR` reads the image body without a size limit. WAHA is a trusted internal service.
