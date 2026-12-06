# Code review — whole codebase, twelfth pass (2026-12-07)

**Scope:** the whole repository at `f3903ec`. This pass covered the internal AI service:
- session analysis (`backend/app/routers/sessions.py`, `ai.py`);
- the LLM client (`llm.py`) and AI settings (`ai_config.py`);
- the RAG knowledge sync (`routers/rag.py`);
- the gateway's instructor list, which the sync reads.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Session analysis | Blank notes erase the stored notes, mark the session completed and still call the model; notes have no size limit | ✅ Fixed |
| 2 | pre-existing | Session analysis | Analyzing a cancelled session marks it completed | ✅ Fixed |

Verification:
- `python -m pytest backend/tests`: 220 passed.
- All 5 new cases fail against the old endpoint. To run them there, the new `NOTES_MAX` constant was stubbed temporarily.
- The sessions screen spec passes (30 tests).
- Not checked in a browser.
- No Go file changed.

---

## 1. Blank or oversized notes

- **File:** [backend/app/routers/sessions.py](../backend/app/routers/sessions.py) (`analyze_session`)
- **Problem:** `AnalyzeRequest.rawNotes` only had to be a string.
- **Failure scenarios:**
  - `{"rawNotes": ""}` replaced the instructor's stored notes with nothing, set the session to `completed`, and still called the model, or saved the canned stub analysis.
  - A multi-megabyte body went into the prompt whole. A provider that rejects JSON mode with a 400 doubles that, because of the one retry.
  - The dashboard only blocks blank notes in the browser.
- **Fix:**
  - The notes are trimmed, then checked before anything is read or spent: they must not be blank, and they are capped at 5000 characters (`NOTES_MAX`).
  - The messages are Indonesian, because the sessions screen shows `detail` (from the ninth pass).
  - The textarea has the same `maxlength`.
- **Tests:**
  - `test_analyze_refuses_blank_or_oversized_notes_before_reading_or_spending` (empty, blank, too-long)
  - `test_analyze_trims_the_notes_it_stores`

## 2. A cancelled session becomes completed

- **File:** the same file.
- **Problem:** the analysis always writes `status='completed'`.
- **Failure scenario:** a session a manager had cancelled is sent notes, for example from an old tab or by direct API use. It then counted as a taught lesson. The screen offers notes only for scheduled sessions, but the endpoint did not check.
- **Fix:** a cancelled session answers 409 and nothing is written. A manager reopens it in the gateway first.
- **Test:** `test_analyze_refuses_a_cancelled_session`

---

## Noted, not changed

When a configured provider fails, the deterministic stub analysis is still saved as the session's analysis. That includes its fixed "parkir" weaknesses and, near the end of a package, an upsell. CLAUDE.md documents this as the service's graceful degradation, and the tests in `test_ai*.py` pin it. Changing it is a product decision, not a review fix.

## Reviewed with no finding

- LLM client:
  - the stored key is used only with the base URL it was saved for;
  - JSON mode is retried once without `response_format`;
  - every parse failure maps to a bounded reason label.
- `ai_config.load` rolls back after a failed read, so the connection stays usable.
- RAG sync:
  - courses in retired categories and hidden instructors are left out;
  - a non-object answer from the gateway degrades instead of failing the sync;
  - the stale-token re-login does not send "Bearer None".
