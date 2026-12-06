# Code review — whole codebase, forty-sixth pass (2026-12-07)

**Scope:** the whole repository at `4c352ad`. This pass covered:
- the Asisten AI screen (`frontend/src/app/dashboard/notifikasi/asisten-ai/`), which had not had a review of its own;
- the gateway endpoints behind it in `core/handlers/aiconfig.go`: `GetAIConfig`, `UpdateAIConfig` and `ResetAIConfig`.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | AI settings | A failed read of the stored settings is taken for "no row". Switching Yani off at that moment erases the stored API key, persona, contact, model and address | ✅ Fixed |
| 2 | pre-existing | AI settings | A failed switch leaves the checkbox flipped, and a successful one discards a persona or contact being edited | ✅ Fixed |
| 3 | pre-existing | AI settings | "Kembalikan Bawaan" (restore defaults) deletes the write-only API key with one click | ✅ Fixed |

Verification:
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Frontend: `ng test` (headless Chrome) passes 1250 tests.
- Run against the old code, all four new tests fail:
  - the switch-off save answered 200 with `apiKeySet: false` and every field at its default;
  - the checkbox stayed off after a failed save;
  - the unsaved persona went back to the stored one;
  - the reset went through without asking.

---

## 1. A failed read erases the assistant's settings

- **File:** [core/handlers/aiconfig.go](../core/handlers/aiconfig.go) (`readAIConfigRow`, `GetAIConfig`, `UpdateAIConfig`)
- **Problem:**
  - `loadAIConfigRow` ignored `First`'s error, so a failed read returned an empty row.
  - `UpdateAIConfig` applies the request to the row it read. The on/off switch sends `{chatEnabled}` alone, so with an empty row it saved empty values for every other field.
  - The API key is write-only, and the screen never receives it. Nothing on the screen showed what had been lost, only that the key was no longer set.
  - This is the same pattern as passes 41 (WhatsApp settings) and 44 (send limits).
- **Failure scenario:**
  1. Yani says something wrong to a customer.
  2. A manager switches it off in a hurry, while the database is struggling.
  3. The save succeeds and erases the stored API key, persona, contact line, model and provider address.
  4. Turning it back on is refused ("Masukkan API key terlebih dahulu", enter an API key first) until someone finds the key again.
- **Fix:**
  - `readAIConfigRow` tells "no row" apart from a failed read.
  - `GetAIConfig` and `UpdateAIConfig` answer 500 "Gagal memuat pengaturan asisten AI" (could not load the AI assistant settings) and write nothing.
  - `loadAIConfigRow` still falls back to the defaults, and is now used only for the contact line in a reply, where the default is a fine stand-in.
- **Test:** `TestPass46FailedReadDoesNotWipeTheAISettings`

## 2. The switch misreports, and switching discards edits

- **Files:**
  - [asisten-ai.component.ts](../frontend/src/app/dashboard/notifikasi/asisten-ai/asisten-ai.component.ts) (`toggleEnabled`, `persist`)
  - [asisten-ai.component.html](../frontend/src/app/dashboard/notifikasi/asisten-ai/asisten-ai.component.html)
- **Problem:** these are the same two flaws pass 44 fixed on Batas Kirim.
  - **After a failure:** the browser flips the checkbox, and a failed save changes nothing Angular is bound to. The switch therefore showed "off" while Yani went on answering customers.
  - **After a success:** `apply` reseeded every draft from the server's answer, so a half-written persona was lost.
- **Fix:**
  - A failed switch puts the checkbox back.
  - A switch-only save updates the status and leaves the drafts as the manager has them.
- **Specs:**
  - `a failed switch puts the checkbox back where the setting is`
  - `switching keeps a persona being edited`

## 3. One click deletes the API key

- **File:** [asisten-ai.component.ts](../frontend/src/app/dashboard/notifikasi/asisten-ai/asisten-ai.component.ts) (`resetAll`)
- **Problem:** "Kembalikan Bawaan" deletes the whole stored row, API key included, without asking. The key is write-only, so undoing a misclick needs whoever holds the key. The button sits next to "Persona Bawaan", which only resets the persona draft.
- **Fix:** a confirmation says the API key, persona, contact, model and address will be deleted, and that the assistant stops replying until a key is entered again.
- **Spec:** `asks first: it deletes the stored API key too`

---

## Reviewed with no finding

- **The API key is bound to the address it was saved for:**
  - changing the address without a new key is refused;
  - saving the screen with the live address in the box does not pin it, so a setup that uses the environment's key keeps working.
- **Switching on with no usable key** is refused with a reason. Otherwise every customer would get the defer-to-human reply.
- **Length checks:**
  - model 128;
  - persona 4000;
  - contact and key 255.
- **`AIChatEnabled`**, read per webhook, treats a failed read as "off". For an auto-reply that is the safe side.

## Also changed

- The opt-out confirmation added in pass 45 had real line breaks inside its template literal. It now uses `\n` escapes. Behaviour is unchanged.
