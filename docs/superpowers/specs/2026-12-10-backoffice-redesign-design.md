# Backoffice redesign: "glass on the frame"

Date: 2026-12-10. Follows the landing page redesign (commit d32d574).

## Intent

Make the staff side (login + `/dashboard/*`) look like the same product as the
new landing page, so moving from the public site into the backoffice feels
continuous. The brand colours and fonts are already shared; what is missing is
the landing's visual language: navy chrome, glass, gold call-to-action, serif
titles with a small eyebrow label, and soft rounded cards.

## Goals

- Navy sidebar in the style of the landing navbar once it has scrolled
  (navy ground, white text, gold marker on the active item).
- A photo band at the top of every screen (facility photo under a navy scrim,
  like the landing hero) holding a frosted glass topbar (breadcrumb, language,
  light/dark, "Lihat situs"), the page eyebrow, title, subtitle, a few glass
  summary chips and the gold primary action. The page ground below is cream.
- Content stays solid: cards, tables, forms and dialogs on white (or the dark
  card colour) with the landing's radius, hairline border and layered shadow.
  The first card overlaps the bottom of the band by about 52px.
- Mockups: Claude Design canvas, page "Backoffice"
  (https://claude.ai/artifact/58ZJcT36Nwb2SfEBhwsFm3).
- Page headers: Fraunces title plus a small uppercase eyebrow, like `lp-head`.
- Primary actions in gold (`btn-cta` look); secondary stay outlined.
- Login page: facility photo under a navy scrim with a frosted form card, the
  same treatment as the landing sign-up section. Emoji feature list replaced
  with the dashboard's line icons.
- Light/dark switch in the topbar (the landing has one, the dashboard did not).
- Works in dark mode and at phone width.

## Non-goals

- No change to behaviour, routes, data, API calls or role gating.
- No copy rewrite beyond what the new layout needs (the backoffice copy
  already has almost no long dashes).
- Public student pages (`/s/:token`, student login) are not part of this.

## Anti-goals

- Glass behind tables or forms. Dense rows must stay easy to read, and blur on
  many panels slows down older phones used for QR scanning.
- Per-screen restyles that drift from the shared classes. Shared primitives
  live in `styles.css` (Angular encapsulation hides component copies).

## Approaches considered

1. **Glass on the frame (chosen).** Glass and navy only on the shell;
   content solid. Same brand, best legibility, cheap on performance.
2. Glass everywhere: every card and table frosted over a photo or gradient.
   Closest match to the landing, but hurts legibility and phone performance.
3. Tokens only: fonts/colours/buttons, layout untouched. Cheapest, but would
   not read as the same design.

## How

- Shell: `dashboard-layout.component.{css,html,ts}`. Sidebar navy, topbar
  glass and sticky inside the scrolling main area, page background a fixed
  soft gradient (cream with faint navy/gold glows; dark-mode variant).
- Shared primitives in `styles.css`: `.page-header`/`.page-title` (+ new
  `.page-eyebrow`), `.glass-card` (solid card despite the name), `.data-table`,
  form inputs, modals, `.btn-primary` to gold.
- Screens with their own heavy CSS (CRM, Sesi, Instruktur, Jadwal Belajar,
  Overview, Sesi Murid, WhatsApp) get touch-ups only where they hard-code
  old colours or radii.
- Eyebrow text per screen comes from the sidebar section the screen sits in
  (one translated key per group), so no per-screen copy is invented.

## Left to the builder

- Exact gradient stops, shadow values and the eyebrow wiring.
- Verification: unit tests + production build; browser check against the
  real gateway, which only allows `http://localhost:4200` (the Docker `web`
  container holds that port, so rebuild it or ask before stopping it).
