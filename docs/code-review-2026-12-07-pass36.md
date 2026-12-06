# Code review — whole codebase, thirty-sixth pass (2026-12-07)

**Scope:** the whole repository at `ced8973`. This pass covered code no earlier pass had reviewed:
- the dashboard shell and the Overview screen (`frontend/src/app/dashboard/dashboard-layout/`, `dashboard/overview/`);
- the landing page's smaller components (`landing-page/chat-bot`, `hero-section`, `instructor-schedule`);
- the AI service's observability and app wiring (`backend/app/ai_metrics.py`, `ai_trace.py`, `main.py`, `models.py`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Overview | The screen every role lands on after sign-in shows the bundled demo data's student counts as the school's own: always for an employee or instructor, and for a manager whenever a read fails | ✅ Fixed |

Verification:
- Frontend: `ng test` (headless Chrome) passes 1240 tests.
- Run against the old `overview.component.ts` and `.html`, the two new specs fail, as do the two existing specs updated to the no-fallback reads.

---

## 1. The Overview shows demo figures as real ones

- **Files:**
  - [overview.component.ts](../frontend/src/app/dashboard/overview/overview.component.ts)
  - [overview.component.html](../frontend/src/app/dashboard/overview/overview.component.html)
- **Problem:**
  - The Overview is the dashboard's default route. The login sends every role there, and the route has no `roleGuard`. Its nav entry is offered to managers and instructors.
  - It read `getStudentsCrm()` and `getSessions()`, the variants that fall back to `MOCK_STUDENTS_CRM` and `MOCK_SESSIONS` on any error. CLAUDE.md keeps that fallback for public content reads, so the landing page renders with the backend down. These figures are business data.
  - `/api/crm/students` is manager-only. An employee's or instructor's read is always a 403, so on every sign-in they saw the demo data's "Siswa Aktif" (active students), "Leads Baru" (new leads) and "Siswa Lulus" (graduated students) counts.
  - A manager saw them whenever either read failed. Nothing on the screen said so.
- **Failure scenario:**
  1. An employee or instructor signs in and lands on the Overview.
  2. The CRM read is refused, and the screen shows the demo dataset's student counts as the school's.
  3. A manager on a flaky connection reads the same invented figures on a bad morning.
- **Fix:**
  - Both reads use the no-fallback variants.
  - A failed read shows "—" for its figures.
  - The three CRM figures are shown, and read, only for a manager.
  - The upcoming-sessions figure is open to any signed-in user (`GET /api/sessions`), so it stays for the other roles.
- **Specs:**
  - `shows an instructor only the session figure, and never reads the CRM`
  - `shows a dash, not demo figures, for a read that failed`
  - The existing specs now stub the no-fallback reads.

---

## Reviewed with no finding

- **`ai_trace.langfuse_client()`** initialises its cached client without a lock, so two first requests at once can each build a `Langfuse`. That is harmless: Langfuse keeps one resource manager per public key under its own lock, so the second client reuses the first's exporter. Its unused `TracerProvider` has no processors and no thread.
- **`ai_metrics`** labels by provider host and outcome only; no message text, prompt or identifier reaches a label.
- **The dashboard shell** filters its nav by role. Every manager-only and instructor route also has `roleGuard`. The Overview and the self-service attendance and leave screens are open to every signed-in role by design.
- **The hero counters** disconnect their observer on destroy and honour reduced motion.

## Noted, not changed

- The landing chat bot is a stub: it answers any question with one of five canned replies chosen at random. A visitor asking about prices may be told the driving schedule. That is a product decision, not a defect in the code.
- The public schedule grid shows a day and time pair with no slot in the data as "Tersedia" (available). It builds the days and times from the slots returned, so one instructor's Monday 08:00 and Tuesday 10:00 show Monday 10:00 as available.
- The instructors' Sesi screen still falls back to the bundled sessions when its read fails. This is deliberate and documented in `sesi.component.ts`: instructors only read there.
