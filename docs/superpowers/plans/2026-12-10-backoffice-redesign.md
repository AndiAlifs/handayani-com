# Backoffice Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give the staff login and every `/dashboard/*` screen the landing page's look: navy sidebar, photo band with a frosted top bar, solid content cards, gold main actions.

**Architecture:** Almost all of it is CSS in two places: the shell (`dashboard-layout`) and the shared dashboard vocabulary in `styles.css`. Each screen's existing `<header class="page-header">` *becomes* the photo band (full-bleed by negative margins), so no screen template has to move its title or buttons. The top bar moves inside the scrolling area and floats over the band. One small pure function gives the breadcrumb its section and label.

**Tech Stack:** Angular 18 standalone components, signals, ngx-translate, Karma + Jasmine.

**Spec:** `docs/superpowers/specs/2026-12-10-backoffice-redesign-design.md`; mockups on the canvas page "Backoffice" (https://claude.ai/artifact/58ZJcT36Nwb2SfEBhwsFm3).

## Global Constraints

- No change to behaviour, routes, API calls, role gating or element ids used by specs (`login-form`, `username`, `password`, `login-submit`, `login-error`, `dashboard-logout`, `sidebar-toggle`).
- Colours from the existing tokens: navy `#0c223f` (`--color-ink`), gold `#e6c15a`, text on navy `#c3cfdf` / `#d6e0ee`, active nav gold text `#f0d27f` on `rgba(230,193,90,0.14)`.
- Band = `/Handayani_3.png` under `rgba(12,34,63,0.84)` (dark mode `rgba(6,15,29,0.86)`); glass = `rgba(255,255,255,0.10)` fill, `rgba(255,255,255,0.20)` border, `blur(18px) saturate(140%)`, with a solid navy fallback when `backdrop-filter` is unsupported.
- Glass only on the frame (top bar, band chips/stats). Tables, forms, dialogs stay solid.
- Every new user-visible string goes in both `id.json` and `en.json`; no long dashes.
- Decision (builder's call, see spec "left to the builder"): the per-screen eyebrow from the mockup is dropped; the top bar breadcrumb "Section / Screen" carries that context. Putting it in CSS-generated content would be read into each heading's accessible name.

## Review Focus

1. A screen with no `.page-header` (Sesi Murid) must still have a readable top bar: the bar gets its own navy band.
2. A header that wraps (long title, three buttons, phone width) must grow the band, never spill white text onto cream.
3. An error message rendered between the header and the first card must sit below the band, not overlap it.
4. Dark mode: band, cards, sidebar and text keep 4.5:1 contrast.
5. Modals and the mobile drawer must still stack above the top bar.

---

### Task 1: Shell (sidebar, top bar, breadcrumb, theme switch)

**Files:**
- Modify: `frontend/src/app/dashboard/dashboard-layout/dashboard-layout.component.{ts,html,css}`
- Modify: `frontend/public/i18n/{id,en}.json` (`DASHBOARD.THEME_DARK`, `DASHBOARD.THEME_LIGHT`, `DASHBOARD.BREADCRUMB`)
- Test: `frontend/src/app/dashboard/dashboard-layout/dashboard-layout.component.spec.ts`

**Interfaces:**
- Produces: `export function activeNav(url: string, items: NavItem[]): NavItem | undefined` (longest route prefix match; `/dashboard` only on exact match, ignores query and fragment). Component: `currentUrl` signal fed by `Router.events` `NavigationEnd`, `current = computed(...)` using `activeNav`, `theme = inject(ThemeService)`.
- Produces CSS contract used by Task 2: the scroll container is `.main-wrapper` (`overflow-y: auto; overflow-x: clip`), it sets `--topbar-space` (5.5rem) and `--main-pad` (2rem, 1.25rem at ≤640px); `.topbar` is absolutely positioned at the top of it; `.main-wrapper:not(:has(.page-header)) .topbar-band` paints the navy band behind the bar.

- [ ] **Step 1: Write failing specs**: `activeNav('/dashboard/kursus?x=1', items)` returns the Kursus item; `activeNav('/dashboard', items)` returns Overview; `activeNav('/dashboard/kursus', items)` does not return Overview; breadcrumb renders the section and label of the current route; clicking `#theme-toggle` calls `ThemeService.toggleTheme()`.
- [ ] **Step 2: Run** `npx ng test --watch=false --browsers=ChromeHeadless --include=**/dashboard-layout.component.spec.ts`. Expected: the new specs fail.
- [ ] **Step 3: Implement** `activeNav`, the router signal, the breadcrumb and theme button in the top bar (glass pill: breadcrumb, language, theme, "Lihat situs"); navy sidebar per mockup `BoKursus`/`BoOverviewDark` (dark sidebar `#060f1d`), gold avatar, user footer.
- [ ] **Step 4: Run** the same command. Expected: all pass.
- [ ] **Step 5: Commit** `feat(dashboard): navy sidebar and glass top bar`.

### Task 2: Shared vocabulary in `styles.css`

**Files:**
- Modify: `frontend/src/styles.css` (dashboard shell section, data-table, modal, buttons)
- Modify: remove local overrides that fight the band: `crm.component.css` (`.page-header`, `.page-title`), `overview.component.css` (`.page-header`, `.page-title`); keep the ≤640px stacking rules in kursus/instruktur/mekanisme only if still needed.

**Interfaces:**
- Consumes: `--topbar-space`, `--main-pad` from Task 1.
- Produces: `.page-header` as the band (`margin: calc(-1 * var(--main-pad)) -100vw 0 calc(-1 * var(--main-pad)); padding: calc(var(--topbar-space) + 1.5rem) 100vw 2rem var(--main-pad)`), white `.page-title` (Fraunces 2.5rem/600, `letter-spacing:-0.02em`), `.page-subtitle` `#d6e0ee`; `.page-header:has(+ .glass-card)` gets `padding-bottom: 4.75rem` and `.page-header + .glass-card` `margin-top: -3.25rem; position: relative`; `.page-header .btn-secondary` glass variant; `.dashboard-shell .btn-primary` gold pill (`#e6c15a` on `#0c223f`, hover `#f0d27f`); `.glass-card` radius 20px, 1px border, `--shadow-md`; `.data-table th` sentence case 13px on `--color-paper`; modal radius 20px.

- [ ] **Step 1: Implement** the rules above, with `.dark` variants.
- [ ] **Step 2: Run** `npm run audit:css` (from `frontend/`). Expected: no new undefined or duplicate classes.
- [ ] **Step 3: Run** the full unit suite. Expected: all pass (1274+).
- [ ] **Step 4: Commit** `feat(dashboard): photo band headers and solid cards`.

### Task 3: Screens that need a touch-up

**Files:**
- Modify: `overview.component.{html,css}`: stats move inside the header (`<header class="page-header has-stats">`, `.has-stats` wraps and gives `.stats-grid` full width), stat cards become glass on the band; the rocket emoji becomes an inline stroke SVG.
- Modify: `whatsapp.component.{html,css}`: `wa-head` becomes `page-header` with `page-title` / `page-subtitle`.
- Modify: any component CSS still using the old blue `rgba(30, 58, 138, …)` or Tailwind blues for chrome (grep), mapped to the tokens.
- Test: `overview.component.spec.ts` keeps passing (stats still rendered and role-gated).

- [ ] **Step 1: Implement** the three changes.
- [ ] **Step 2: Run** the full unit suite. Expected: all pass.
- [ ] **Step 3: Commit** `feat(dashboard): overview and whatsapp headers on the band`.

### Task 4: Login page

**Files:**
- Modify: `frontend/src/app/auth/login/login.component.{html,css}`
- Test: `login.component.spec.ts` keeps passing.

- [ ] **Step 1: Implement** per mockup `BoLogin`: photo `/Handayani_1.png` under `rgba(12,34,63,0.78)`, top row with logo, language and theme buttons; left pitch (glass label "Handayani Apps untuk staf", Fraunces title, four line-icon features replacing the emoji); right frosted form card (`rgba(255,255,255,0.92)`, radius 24px) with the existing fields, error, gold submit, demo-credentials block where it shows today, and links "Kembali ke situs" / "Murid? Buka Area Murid" (`/murid`). Stacks under 900px.
- [ ] **Step 2: Run** the full unit suite. Expected: all pass.
- [ ] **Step 3: Commit** `feat(auth): login page on the landing look`.

### Task 5: Verify

- [ ] `npx ng build`: succeeds; initial bundle stays within ~3 kB of 531 kB.
- [ ] Browser on the real gateway (rebuild the Docker `web` container on :4200): login, Kursus, Overview, CRM, Sesi Murid; light and dark; 1440, 768 and 375 wide; the five Review Focus cases.
- [ ] Commit the spec and plan with the last task.
