# Seeded Accounts & Data Reference

**Date:** 2026-06-21 · **Status:** Active reference · **Owner:** Andi Alifsyah

All login accounts live in the **Go / NYAMPE core service** (`core/seed/seed.go`).
The browser authenticates against the Go gateway at `/api/auth/login` (its native `/api/login`).
The content tables (courses, mechanisms, CRM students, sessions) are seeded by the same service from
`core/seed/content_catalog.sql` + `core/seed/content_demo.sql` — they hold no login accounts.

> ⚠️ **Demo data.** Every password equals its username. Seeded only with `SEED_DEMO=true`
> (compose and the staging overlay set it). Without it — production — the gateway seeds the
> catalogue, settings and categories plus one super admin `admin` whose password comes from
> `SEED_ADMIN_PASSWORD`, and none of the accounts below.

## Login accounts (Go service)

### Managers / Admins
| Username | Password | Role | Notes |
|---|---|---|---|
| `admin` | `admin` | manager | Super admin |
| `admin2` | `admin2` | manager | Regular manager |
| `admin_kendari` | `admin_kendari` | manager | Kendari office manager |

### Instructors
| Username | Password | Full name | Learners seeded |
|---|---|---|---|
| `instructor1` | `instructor1` | Instruktur Utama | 3 |
| `instruktur_bambang` | `instruktur_bambang` | Bambang Wijaya | 4 |
| `instruktur_sari` | `instruktur_sari` | Sari Lestari | 4 |
| `instruktur_joko` | `instruktur_joko` | Joko Susanto | 4 |
| `instruktur_dewi` | `instruktur_dewi` | Dewi Anggraini | 4 |
| `instruktur_agus` | `instruktur_agus` | Agus Setiawan | 4 |
| `instruktur_maya` | `instruktur_maya` | Maya Puspita | 4 |
| `instruktur_hendra` | `instruktur_hendra` | Hendra Gunawan | 4 |
| `instruktur_ratna` | `instruktur_ratna` | Ratna Sari | 4 |

Each instructor is seeded with their learners, learning plans (mix of planned/completed),
and sample sessions (one completed + one active).

### Employees (attendance)
| Username | Password | Role |
|---|---|---|
| `karyawan1` … `karyawan7` | same as username | employee |
| `hidayat` | `hidayat` | employee |

## Content data (`core/seed/content_*.sql`)

| Table | Rows | Coverage |
|---|---|---|
| `courses` | 50 | Mengemudi, Menjahit, Komputer, Bahasa Inggris/Mandarin/Jepang, Tata Boga, Kecantikan, Otomotif, Las |
| `mechanisms` | 14 | SIM A & C application pipeline + perpanjangan |
| `students_crm` | 40 | 10 lead · 22 active · 8 completed |
| `sessions` | 45 | completed (with Gemini AI analysis), scheduled, cancelled |

The 8 named instructors above are the same names referenced by `sessions.instructor_name`,
so the two line up **by name**. (IDs differ: users get identity ids, the demo sessions use
fixed `instructor_id` 1–8.)

## How to load

**Go service:** runs `seed.RunAll()` on startup (idempotent — skips rows that already exist).
`content_catalog.sql` runs only while `courses` and `mechanisms` are both empty, and
`content_demo.sql` only while `students_crm` and `sessions` are. To re-seed from scratch, wipe the
database (`docker compose down -v`) and start again.
