# Code review — whole codebase, thirty-fourth pass (2026-12-07)

**Scope:** the whole repository at `29a5991`. This pass covered the Notifikasi screen (`frontend/src/app/dashboard/notifikasi/notifikasi.component.*`), which no earlier pass had reviewed, and the save path behind it (`core/handlers/notifications.go`: `UpdateNotification`, `validateTemplate`, `templateTokens`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Template validation | A token right after a stray `{` is never checked, so a placeholder the kind cannot fill is saved and sent literally | ✅ Fixed |
| 2 | pre-existing | Template save | A template has no length limit | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: the Notifikasi specs pass (92).
- Run against the old `notifications.go`, both new tests fail. The scanner found only `{jam}` in `"Halo {nama {murid}, jam {jam}"`, and a 4001-character template saved.

---

## 1. A token after a stray brace escapes validation

- **File:** [core/handlers/notifications.go](../core/handlers/notifications.go) (`templateTokens`)
- **Problem:**
  - The scanner reads from a `{` to the next `}`. When that span holds a space or another `{`, it is prose, and the scanner jumped past the closing `}`.
  - In `"Halo {nama {murid}"` the span is `{nama {murid}`. It is prose, so the scanner skipped it, and the real token `{murid}` inside it was never checked.
  - Rendering does not care about the stray brace. `renderTemplate` replaces each token wherever it appears and leaves any token it has no value for in place.
- **Failure scenario:**
  1. A manager edits the website greeting, which offers `{nama}` and `{kursus}`. They mistype an opening brace and use a student-only `{murid}`: `Halo {kursus {murid}`.
  2. The save is accepted.
  3. Every new lead receives a WhatsApp containing the literal text `{murid}`, which save-time validation exists to prevent.
- **Fix:** on a prose span the scanner steps past only its opening brace, so a token inside the span is still found and checked.
- **Test:** `TestPass34TokenAfterAStrayBraceIsChecked`, for the scanner and the save. `TestTemplateTokensIgnoresProse` still passes.

## 2. Templates have no length limit

- **Files:**
  - [core/handlers/notifications.go](../core/handlers/notifications.go) (`UpdateNotification`)
  - [notifikasi.component.html](../frontend/src/app/dashboard/notifikasi/notifikasi.component.html)
- **Problem:**
  - `template_text` is an unbounded `text` column, and the save accepted any length.
  - Every send to every recipient carries the whole template.
- **Fix:** the save refuses more than 4000 characters, with a reason. The textarea has the same `maxlength`.
- **Test:** `TestPass34TemplateLengthIsBounded`

---

## Reviewed with no finding

- **The save writes only the fields sent**, so a toggle and a wording edit by two managers do not overwrite each other. It never writes the dispatcher's `last_sent_date`.
- **Lead time** cannot be negative. The daily schedule's send time must be within the day.
- **A blank template** restores the shipped wording rather than sending an empty message.
- **The screen** replaces a row with the server's answer after a save, so it shows what was stored. One save runs at a time.

## Noted, not changed

- `UpdateNotification` treats any failed read of the row as "no row yet" and inserts one. On a real read error that insert meets the unique index and answers 500, which is the right outcome reached indirectly.
- The "Tersimpan" (saved) indicator's 2.5-second timer is not cancelled. A second save within that time loses its indicator early.
