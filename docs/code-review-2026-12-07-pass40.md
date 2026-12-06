# Code review — whole codebase, fortieth pass (2026-12-07)

**Scope:** the whole repository at `9bf8114`. This pass covered code no earlier pass had reviewed:
- the Jadwal Belajar (lesson schedule) screen (`frontend/src/app/dashboard/jadwal-belajar/`) and the gateway's learning-plan handlers (`AdminGetLearningPlans`, `AdminUpdateLearningPlan`, `AdminDeleteLearningPlan`);
- the frontend's shared pieces:
  - `core/utils/format-hours.ts` and `course-duration.ts`;
  - `ThemeService` and `LanguageService`;
  - the navbar;
  - `authInterceptor`;
- the AI service's `auth.py` and `ai_config.py`, checked against the gateway's `auth/jwt.go` and `resolveAIConfig`.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Landing page | With site data blocked, `ThemeService` throws on creation, and the hero and navbar that inject it cannot be built | ✅ Fixed |
| 2 | pre-existing | HTTP | With site data blocked, `authInterceptor` throws on every request, so the landing page shows the bundled sample catalogue instead of the real one | ✅ Fixed |

Verification:
- Frontend: `ng test` (headless Chrome) passes 1243 tests.
- Run against the old `theme.service.ts` and `auth.interceptor.ts`, all three new specs fail.

---

## 1. The theme throws when storage is blocked

- **File:** [theme.service.ts](../frontend/src/app/core/services/theme.service.ts)
- **Problem:**
  - A browser set to block site data (Chrome's "block all cookies", some privacy modes) throws a `SecurityError` on any `localStorage` access.
  - `LanguageService` guards every call for that reason. `ThemeService` did not: its constructor read `localStorage` bare.
  - The landing page's hero and navbar inject it, so creating them threw, and the public page did not render for those visitors.
- **Fix:**
  - Reads and writes are guarded. With storage blocked the page starts light, and the toggle still works; the choice is just not remembered.
  - The class on `<html>` is set with `classList.toggle`.
- **Spec:** `works, unremembered, when storage is blocked`

## 2. Every request throws when storage is blocked

- **File:** [auth.interceptor.ts](../frontend/src/app/core/interceptors/auth.interceptor.ts)
- **Problem:**
  - The interceptor read the token with a bare `localStorage.getItem` for every request outside `/api/public/`. That includes the landing page's catalogue reads.
  - The throw became the request's error, and `ApiService` answered with its bundled fallback. Those visitors saw the sample courses, a course picker offering only "belum yakin" (not sure yet), and pricing buttons that open WhatsApp instead of the form.
  - The 401 path's `removeItem` calls were unguarded too.
- **Fix:**
  - The read is guarded, and no storage means no token.
  - The 401 cleanup is guarded, and the redirect and rethrow still happen.
- **Specs:**
  - `with storage blocked still sends the request, with no token`
  - `with storage blocked still redirects and rethrows on a 401`

---

## Reviewed with no finding

- **Jadwal Belajar:**
  - a student's plans load with a guard against a slow answer for a previously selected student;
  - the quota preview counts only planned lessons from today on, as the gateway's `reserves` does;
  - bulk scheduling reports skipped and quota-limited dates;
  - the conflict prompt only acts on the payload it was raised for.
- **`AdminUpdateLearningPlan`:**
  - it re-reads under the instructor locks and refuses a lesson just moved to another instructor;
  - it frees the lesson's own previous reservation before checking quota;
  - it writes only the edited columns.
- **Deleting a lesson** cannot orphan anything: sessions copy the planned material and hold no reference to the lesson.
- **`course-duration.ts`** renders the same "N Pertemuan (H Jam)" text as the gateway's `renderCourseDuration`.
- **The AI service's token check:**
  - it fails closed without `JWT_SECRET`;
  - a non-numeric `user_id` is a 401;
  - the gateway mints only one kind of token, so no other token can be replayed here.
- **`ai_config.resolve`** matches `resolveAIConfig` rule for rule, including binding the stored key to the base URL it was saved for.

## Noted, not changed

- `AuthService` reads and writes `localStorage` unguarded as well. It runs only on the login page and the dashboard, which cannot work without storage anyway, since the session token lives there.
- `AdminGetLearningPlans` ignores a malformed `start_date` or `end_date` and falls back to the current month, without saying so.
