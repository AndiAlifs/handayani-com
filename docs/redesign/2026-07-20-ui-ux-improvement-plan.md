# YPA Handayani — UI/UX Improvement Plan

**Date:** 2026-07-20
**Author:** Design/dev pass via `ui-ux-pro-max`
**Status:** Direction approved (Direction A), landing page detailed; dashboard scoped as a follow-up phase
**Interactive mockup (before/after):** https://claude.ai/code/artifact/b687b32d-7c7f-4d56-80f5-d177134391bf

---

## 1. Summary

This is a **bold redesign** of the YPA Handayani web app, delivered in two sub-projects:

1. **Landing page** (public, conversion-first) — detailed in this document, ready to implement.
2. **Dashboard** (authenticated staff/instructor tools) — outlined here; gets its own spec before implementation.

The brand is **evolved, not replaced**: the logo-derived deep blue + gold and the existing Fraunces + Plus Jakarta Sans type pairing stay. What changes is the *treatment* — a cinematic, trust-forward hero; a real SVG icon system; clearer pricing and social proof; layered depth; tasteful motion; and a properly designed light **and** dark theme.

### Decisions locked
| Decision | Choice |
|---|---|
| Ambition | Bold redesign |
| Order | Landing page first, then dashboard |
| Brand | Evolve it (keep blue + gold, refine shades / add warm neutrals) |
| Art direction | **A — "Trusted Institution"** (editorial authority + conversion structure) |
| Motion | Tasteful & standard (scroll-reveal, count-ups, hover micro-interactions; `prefers-reduced-motion` honored; no heavy deps) |

### Design intelligence basis
The product is a **trust-driven adult vocational service** (official SIM certification, sewing, computer, language courses) in Kendari. The matched patterns are **Trust & Authority + Social Proof** landing structures with a **Soft-UI-Evolution** aesthetic (subtle depth, WCAG AA+, excellent performance, full light/dark). Recommended motion: staggered reveals (`back.out` easing, 300–450ms) with reduced-motion fallbacks. Anti-patterns to avoid: hidden reviews, no location/map, emoji-as-icons.

---

## 2. Goals & non-goals

**Goals**
- Raise perceived credibility and premium feel to match a real financial decision (course enrollment).
- Make the #1 differentiator — **exam-free official SIM certification** — impossible to miss.
- Lift conversion: clearer pricing, social proof at the decision point, low-friction WhatsApp CTAs.
- Fix concrete quality issues (emoji icons, flat repetition, scattered trust signals).
- Ship a first-class, accessible light **and** dark experience.

**Non-goals (this phase)**
- No backend/API changes. The frontend's graceful-degradation mock-data fallback pattern is preserved exactly.
- No new domain features or routes.
- No content rewrite beyond microcopy polish (Indonesian stays primary; `id` + `en` both updated for any new strings).
- Dashboard visuals are **not** redesigned in this sub-project.

---

## 3. Constraints & guardrails

- **Stack:** Angular 18 standalone components, per-component CSS, global tokens in `frontend/src/styles.css`. No NgModules.
- **JSON is camelCase** across the wire; no model/field changes needed for this pass.
- **i18n:** `@ngx-translate`, default `id`, also `en`. Every new user-facing string added to `public/i18n/id.json` and `en.json`.
- **Graceful degradation is load-bearing:** all reads still fall back to `core/services/mock-data.ts`; the page must look correct with the backend down. No redesign step may depend on live data.
- **Performance budget:** production build caps — initial ≤ 500 kB warn / 1 MB error; per-component styles ≤ 8 kB warn / 16 kB error (`angular.json`). Keep component CSS lean; prefer shared utilities.
- **No heavy animation library** for "tasteful & standard" motion — use CSS transitions + a tiny `IntersectionObserver` reveal utility (and/or Angular animations). Revisit GSAP only if a later phase needs choreography.
- **Accessibility is a gate, not a nicety** (see §7).

---

## 4. Evolved design system (tokens)

These extend `frontend/src/styles.css`. **Existing variable names are kept as aliases** so no component breaks mid-migration; new tokens are added alongside.

### 4.1 Color — light
| Token | Value | Role |
|---|---|---|
| `--color-ink` | `#0c223f` | New deep-navy anchor (hero, dark blocking) |
| `--color-primary` | `#1b4e8c` | Brand blue (kept) |
| `--color-primary-light` | `#2f6fc0` | Interactive blue |
| `--color-accent` | `#c99b2e` | Gold (kept) — used as a *precious* accent |
| `--color-accent-light` | `#e6c15a` | Gold highlight / gradient stop |
| `--color-success` | `#1f7a3d` | Guarantee / available (evolved green) |
| `--color-bg` | `#ffffff` | Base surface |
| `--color-paper` | `#faf7f0` | **New** warm section background |
| `--color-cream` | `#f3ece0` | **New** warm band / trust strip |
| `--color-text` | `#16233a` | Body ink |
| `--color-text-secondary` | `#5a6b82` | Muted |
| `--color-border` | `#e7ddc9` (warm) / `#e2e8f0` (cool) | Hairlines |

### 4.2 Color — dark
Deep navy grounds (`#0a1220` page, `#0f1a2c` card), gold shifts brighter (`#e6c15a`) to hold contrast, text `#e8eef7` / `#93a3ba`, borders `#22304a`. Dark theme is designed, not inverted (per artifact-design guidance).

### 4.3 Typography
- **Display:** `Fraunces` (kept) — editorial serif for headlines, section titles, prices, card titles. Use optical sizing + occasional italic on the accent word.
- **Body/UI:** `Plus Jakarta Sans` (kept).
- **Type scale:** `clamp()`-based — hero `clamp(2rem, 5vw, 3.25rem)`, section title `clamp(1.75rem, 3.5vw, 2.5rem)`, body `1rem` (min 16px), caption `0.8125rem` (never < 12px).
- **Numerics:** `font-variant-numeric: tabular-nums` on prices and stats.
- `text-wrap: balance` on headings.

### 4.4 Depth, radius, motion
- **Shadows:** soft, layered (Soft-UI-Evolution) — replace the flat single-shadow cards. Two-stop shadow stack for cards; stronger on hover.
- **Radius:** cards `16–18px`, chips/pills `999px`, media `12–16px`.
- **Motion tokens:** `--dur-fast: 150ms`, `--dur-base: 250ms`, `--ease-out: cubic-bezier(.22,1,.36,1)`, reveal stagger `back.out`-style ~400ms. All wrapped by `@media (prefers-reduced-motion: reduce)` → transitions collapse to none.

### 4.5 Icon system (replaces emoji)
Introduce a small, consistent **outline SVG icon set** (Lucide/Tabler-style, `stroke-width:2`). Provide category → icon mapping for courses:

| Category | Icon |
|---|---|
| Mengemudi | car |
| Menjahit | needle / scissors |
| Komputer | laptop |
| Bahasa Inggris / Mandarin | globe / languages |
| (fallback) | book |

Implementation: replace `getCategoryIcon()` (currently returns 🚗🧵💻🇬🇧🇨🇳 in `frontend/src/app/landing-page/course-pricing/course-pricing.component.ts:40`) with an icon key + a shared `IconComponent` (or inline `<svg>` template map). No emoji anywhere in UI chrome.

---

## 5. Section-by-section plan (landing)

Section order is retained (it already follows a sound Trust + Social-Proof flow). Each section lists **before → after**.

### 5.1 Navbar (`shared/components/navbar`)
- **Before:** static bar, text links, lang/theme toggles, login + contact.
- **After:** transparent-over-hero → solid-on-scroll transition; refined active/hover states; gold CTA pill for "Konsultasi"; keep lang + theme + login; ensure 44px touch targets and visible focus. Mobile menu polished (motion on open, larger tap targets).

### 5.2 Hero (`landing-page/hero-section`) — flagship
- **Before:** flat white block, small badge, serif headline, 2 CTAs, guarantee as a small link, 3-image grid, stats row.
- **After:**
  - Cinematic **navy hero** with subtle gold radial wash + ornamental ring.
  - Editorial headline with italic-gold accent word; concise subhead.
  - **Guarantee promoted** to a hero card ("Bebas Ujian Teori & Praktik" + one-line explainer + shield icon).
  - Primary gold CTA + WhatsApp secondary.
  - **Photo collage** (layered, framed) from the existing `Handayani_1/2/3.png` + a floating "Resmi & Legal" credibility medal.
  - Stat tiles (`500+ alumni`, `10+ instruktur`, `6 program`) with **count-up on scroll**.
  - A **trust strip** below the fold (AC car, patient instructors, flexible schedule, guided-until-competent).

### 5.3 Course pricing (`landing-page/course-pricing`)
- **Before:** category tabs with emoji, cards with emoji + flat styling, equal-weight pricing, WA CTA.
- **After:** SVG category icons in tabs; cards with image + gradient scrim + **icon chip**, `Fraunces` title, duration with clock icon, **clear price hierarchy** (course fee = hero number, registration secondary), **star rating + alumni count**, "Terlaris" ribbon on the popular pick, hover lift, gold CTA. Staggered reveal on tab change.

### 5.4 Testimonials (`landing-page/video-testimonial`)
- **Before:** 3 generic text quotes + a raw Instagram embed (external script; layout/perf/privacy cost).
- **After:** refined quote cards with avatar, name, program, **star rating**, and a quote mark; replace the blocking IG `<script>` embed with a lazy, click-to-load facade (privacy + performance). Consider a compact carousel on mobile.

### 5.5 SIM mechanism (`landing-page/sim-mechanism`)
- **Before:** guarantee highlight box, numbered timeline of requirements + costs, total estimate.
- **After:** stronger **guarantee band** tying back to the hero promise; timeline restyled as a refined vertical stepper with gold connectors and cost chips; total-cost card emphasized as a reassuring summary (transparent pricing = trust). Reveal-on-scroll per step.

### 5.6 Instructor schedule (`landing-page/instructor-schedule`)
- **Before:** instructor list (initial-only avatars) → select → weekly availability grid; booked slots masked to "Terisi".
- **After:** polished instructor cards (avatar treatment, gender/age/vehicle chips), clearer selected state; schedule grid restyled with legible status pills (available / booked-"Terisi" / holiday) and better small-screen behavior (horizontal scroll container, sticky time column). **Name-masking on booked slots is preserved** (privacy). Legend refined.

### 5.7 Instagram feed (`landing-page/instagram-feed`)
- **Before:** external embeds.
- **After:** lazy-loaded, framed gallery consistent with the new card system; graceful placeholder when offline; no layout shift (reserve aspect-ratio boxes → CLS < 0.1).

### 5.8 CTA + footer (`landing-page/cta-footer`)
- **Before:** CTA card with two WhatsApp buttons; footer with brand, address/map link, program + info links.
- **After:** bold gold-accented CTA band on navy; keep both WhatsApp numbers with brand-WA icon; footer restructured with clearer columns, map link retained (avoid "no map" anti-pattern), refined type and spacing; add subtle motion on entry.

### 5.9 Chatbot (`landing-page/chat-bot`)
- **Before:** floating widget.
- **After:** restyle launcher + panel to match the system (gold launcher, navy header, refined message bubbles, visible focus, keyboard-dismiss). No behavior change.

---

## 6. Implementation approach & phasing

Work bottom-up: land the design system first so every component inherits it.

| Phase | Scope | Key files |
|---|---|---|
| **0 — Foundations** | Evolved tokens, type scale, buttons, card system, motion utilities, `IntersectionObserver` reveal directive, shared SVG icon set/component | `frontend/src/styles.css`, new `shared/` icon + reveal utilities |
| **1 — Navbar + Hero** | Flagship section | `shared/components/navbar`, `landing-page/hero-section` |
| **2 — Courses** | Icons + card redesign + price hierarchy + ratings | `landing-page/course-pricing` (+ replace `getCategoryIcon`) |
| **3 — SIM + trust** | Guarantee band, stepper, totals | `landing-page/sim-mechanism` |
| **4 — Testimonials + Instructors** | Quote cards, lazy IG facade, schedule grid | `landing-page/video-testimonial`, `landing-page/instructor-schedule` |
| **5 — IG feed + CTA/footer + chatbot** | Remaining sections | `landing-page/instagram-feed`, `cta-footer`, `chat-bot` |
| **6 — QA** | A11y, responsive, dark mode, perf, unit tests green | all |

Each phase is independently shippable and keeps the app fully functional with the backend down.

---

## 7. Accessibility & performance gates (Definition of Done)

Every phase must pass:
- **Contrast** ≥ 4.5:1 body / 3:1 large text, in **both** themes.
- **Focus** visible on all interactive elements (never remove focus rings).
- **Touch targets** ≥ 44×44px, ≥ 8px spacing.
- **Keyboard**: full nav, logical order, escape closes menus/chat.
- **Icons**: SVG only (no emoji); decorative `aria-hidden`, icon-only buttons get `aria-label`.
- **Motion**: `prefers-reduced-motion: reduce` disables non-essential animation.
- **Responsive**: verified at 375 / 768 / 1024 / 1440; no horizontal body scroll; zoom not disabled.
- **CLS < 0.1**: reserve space for images/embeds (`aspect-ratio`); lazy-load below-the-fold media; keep the IG embeds off the critical path.
- **i18n**: `id` + `en` both updated; no hardcoded new strings.
- **Tests**: existing Karma/Jasmine specs still pass (`ng test`).

---

## 8. Risks & mitigations
| Risk | Mitigation |
|---|---|
| Per-component CSS exceeds 8 kB budget | Push shared patterns (cards, buttons, chips, reveals) into global utilities; keep component CSS thin. |
| Instagram embeds hurt perf/privacy | Replace live `<script>` embeds with lazy click-to-load facades + reserved aspect boxes. |
| Token migration breaks a component mid-way | Keep old variable names as aliases to new values; migrate section by section. |
| Motion feels "AI-generated"/excessive | Keep it tasteful & standard; one orchestrated hero moment, restrained elsewhere; honor reduced-motion. |
| Dark mode regressions | Token-level theming; QA every section in both themes as part of each phase. |

---

## 9. Sub-project 2 — Dashboard (follow-up, not this phase)

After the landing page ships, the dashboard gets its own spec. High-level intent: apply the same evolved token system to the dashboard shell (sidebar, topbar), tighten data density and states (loading/empty/error), redesign the overview into a proper stat-tile + chart layout, and modernize the CRUD tables/forms (kursus, instruktur, mekanisme, CRM, sesi, WhatsApp, absensi/cuti). Density dial will be higher than the marketing site. That work is tracked separately once landing is done.

---

## 10. Appendix — concrete issues found in audit
- Emoji used as icons in `course-pricing.component.ts` (`getCategoryIcon`, line ~40) — appears in both category tabs and cards. **Replace with SVG.**
- Trust signals scattered; exam-free guarantee under-emphasized relative to its importance.
- Testimonials are placeholder text; no ratings/credibility markers.
- Instructor avatars are initials only.
- Instagram embeds rely on external scripts (perf/privacy/CLS).
- "Clean minimal" cards are visually flat and repetitive — the redesign adds a deliberate depth + hierarchy system.
