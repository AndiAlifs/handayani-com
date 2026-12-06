# Code review — whole codebase, sixth pass (2026-12-07)

**Scope:** the whole repository at `82a8fcc`. This pass covered:
- the WhatsApp send policy, opt-outs and webhook;
- the AI settings;
- the lesson-clash rules;
- the student link and QR endpoints and the instructor's scan;
- the course and mechanism catalogue;
- the Python LLM client, RAG knowledge base and WhatsApp reply path.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Students | Rotating a student's link writes the whole student row back, which can erase a quota deduction | ✅ Fixed |
| 2 | pre-existing | Chatbot | The knowledge base still lists courses whose category has been retired | ✅ Fixed |
| 3 | pre-existing | WhatsApp | A late or out-of-order ack moves a message's status backwards and out of the rate counts | ✅ Fixed |
| 4 | nit | AI settings | Contact info and API key length are not checked (a generic 500 on save) | ✅ Fixed |
| 5 | nit | Catalogue | Courses and mechanisms accept negative amounts and blank names | ✅ Fixed |

Verification:
- `go build ./...`, `go vet ./...` and `go test ./...` in `core/`: all packages pass.
- `python -m pytest backend/tests`: 215 passed.
- Every new or changed test fails on the pre-fix code.
- The new knowledge-base query was run against SQLite: it excluded a retired category's course and kept an uncategorised one. **It has not been run against Postgres,** because no database was available here. It uses only a `LEFT JOIN` and the boolean `is_active` column.
- No frontend file changed.

---

## 1. Rotating a link can erase a quota deduction

- **File:** [core/handlers/studentqr.go](../core/handlers/studentqr.go) (`AdminRotateStudentToken`, `loadStudentForLink`, new `saveStudentTokens`)
- **Problem:** both handlers read the student and then wrote the whole row back with `Save`, including:
  - `remaining_quota_hours`
  - `instructor_id`
  - `is_active`
- **Failure scenario:** an instructor closes a 2-hour lesson, so the balance goes from 10 to 8. At the same moment a manager rotates the student's leaked link. The rotate writes 10 back, so the lesson was taught for free. A reassignment or archive made in between is undone the same way.
- **Fix:** only `public_token` and `qr_code` are written.
- **Test:** `TestStuAdminRotateStudentTokenKeepsAConcurrentDeduction`

## 2. The chatbot quotes retired courses

- **File:** [backend/app/routers/rag.py](../backend/app/routers/rag.py) (`_course_chunks`)
- **Problem:**
  - The landing page shows only courses whose category is active.
  - Retiring a category is what the delete endpoint tells managers to do instead of deleting it.
  - The knowledge base still selected every course, so the public `/api/rag/knowledge-sync` and Yani kept offering retired courses.
- **Fix:** the query leaves out courses whose category exists and is inactive. A course whose category has no master row is kept, as on the landing page.
- **Test:** `test_course_chunks_*` in `test_rag.py` checks the new query.

## 3. Acks can move a message backwards

- **File:** [core/handlers/whatsapp_webhook.go](../core/handlers/whatsapp_webhook.go) (`message.ack`, new `ackReplaceableStatuses`)
- **Problem:** the handler wrote whatever status the ack mapped to.
  - A late ack 0 turned a sent message back into `pending`. `pending` is not counted in the per-minute, per-hour, per-day or per-contact send windows, so the queue could send one message more than the policy allows.
  - A late "delivered" could also replace "read".
- **Fix:** an ack only ever moves a message forward: pending, then sent, then delivered, then read.
  - A failure ack applies only to a message that is still pending or sent.
  - A delivered or read ack overrides an earlier failure, since it proves the message arrived.
  - A stale ack no longer pushes an unchanged row to the dashboard.
- **Test:** `TestMsgWebhookAckNeverMovesBackwards`

## 4. AI settings: contact info and API key length (nit)

- **File:** [core/handlers/aiconfig.go](../core/handlers/aiconfig.go) (`UpdateAIConfig`)
- **Fix:** both columns are `varchar(255)`. Longer values now get a 400 that names the field, instead of failing on Postgres as a bare "Gagal menyimpan".
- **Test:** `TestUpdateAIConfigShortFieldLimits`

## 5. Negative amounts and blank names in the catalogue (nit)

- **Files:** [core/handlers/courses.go](../core/handlers/courses.go) (`validateCourseInput`), [core/handlers/mechanisms.go](../core/handlers/mechanisms.go) (`validateMechanismInput`)
- **Fix:**
  - A course needs a category, and its price and registration fee can't be negative.
  - A mechanism needs a name, and its cost can't be negative.
  - Before this, both the landing page and the knowledge base showed "Rp-500.000", and the knowledge base's total SIM administration cost dropped by that amount.
- **Tests:** new cases in `TestStuCoursesCRUD` and `TestStuMechanismsCRUD`. The mechanism update-failure case now sends a valid body.

---

## Reviewed with no finding

- The WhatsApp send policy: limits and quiet hours, including a window that wraps past midnight.
- Opt-outs:
  - adding one is idempotent;
  - keyword opt-out and opt-back-in;
  - automated messages that were already queued are checked again when sent.
- Inbound webhook: the HMAC check, the size cap, and the unique `waha_message_id` that stops a re-delivered message getting a second reply.
- AI settings: base-URL validation, and a saved key is only ever sent to the address it was saved for.
- Lesson clash rules and the instructor locks taken in a fixed order.
- LLM client: every error is caught by the callers, which fall back to the canned reply.
- RAG: the hidden-instructor filter (`is_public`).
