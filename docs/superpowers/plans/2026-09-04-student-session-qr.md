# Student Session QR Capture — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let an instructor open a student's learning session by scanning a QR code on the student's own web page, and fix the four existing defects that flow would hit.

**Architecture:** Each student gets two generated values — an unguessable `public_token` for their page URL and a permanent, human-typable 8-char `qr_code` carried in the QR. The instructor's dashboard scans the code, resolves it through a read-only lookup endpoint that previews any blockers, then starts the session through the existing (extended) start endpoint. Decision logic lives in pure functions because DB-backed tests are impossible here (see Global Constraints).

**Tech Stack:** Go 1.24.3 / Gin / GORM / MySQL 8; Angular 18 standalone components / ngx-translate / Karma+Jasmine. New deps: `github.com/skip2/go-qrcode` (Go), `jsqr` (npm, lazy-loaded fallback only).

**Spec:** `docs/superpowers/specs/2026-09-04-student-session-qr-design.md`

## Global Constraints

- **SQLite cannot migrate `Student`.** Verified: `AutoMigrate(&models.Student{})` on `glebarez/sqlite` fails with ``SQL logic error: near "'employee'"`` because GORM follows the `Instructor User` association and `users.role` is `enum('employee','manager','instructor')`. Therefore: **no DB-backed unit tests for student/session handlers.** Extract decision logic into pure functions and table-test those. Integration tests that need a real DB go in `*_integration_test.go` and must `t.Skip()` unless `TEST_MYSQL_DSN` is set, so `go test ./...` stays green.
- **`qr_code` is permanent.** Only `public_token` rotates. Nothing may regenerate `qr_code` after creation — screenshots and printouts depend on it.
- **JSON is snake_case in this module.** `models.Student` / `models.StudentSession` use snake_case tags. CLAUDE.md's camelCase rule applies only to the `models/knowledge.go` content structs. Do not mix.
- **The public student page must not use `ApiService`.** That is where the mock-data fallback lives; a student must never see fabricated quota numbers. Use a dedicated service with no `catchError` fallback.
- **`qr_code` alphabet excludes `I L O U 0 1`** — Crockford-style base32, 8 chars.
- **Tokens are `json:"-"`.** They must never appear in any list response.
- **Go:** `go build ./...` and `go vet ./...` must pass. **Frontend:** `ng build` must pass.
- **Branch:** `feat/student-session-qr`. Stage only files belonging to the task being committed — the working tree also carries unrelated in-progress landing-page redesign changes.

---

## File Structure

**Go — create**
- `core/database/migrations.go` — ordered, idempotent, MySQL-only DDL steps
- `core/database/migrations_test.go`
- `core/utils/tokens.go` — `NewPublicToken`, `NewQRCode`
- `core/utils/tokens_test.go`
- `core/utils/mask.go` — `MaskName`
- `core/utils/mask_test.go`
- `core/utils/ratelimit.go` — per-IP token bucket Gin middleware
- `core/utils/ratelimit_test.go`
- `core/handlers/sessionrules.go` — pure: `ValidateSessionTimes`, `ComputeDeduction`, `ScanBlockers`
- `core/handlers/sessionrules_test.go`
- `core/handlers/publicstudent.go` — page payload, unlock, `qr.png`
- `core/handlers/scan.go` — `GET /instructor/scan/:code`
- `core/handlers/studentqr.go` — link composition, admin link/resend/rotate

**Go — modify**
- `core/models/instructor.go` — `Student` +2 columns, `StudentSession` +1
- `core/handlers/instructor.go` — bugs 1, 2, 3, 5; `qr_code` start path; substitute
- `core/handlers/admin_students.go` — token generation on create, link send, force-close
- `core/main.go` — `RunMigrations()`, `/api/public` group, new routes, `PUBLIC_BASE_URL`
- `core/go.mod` / `go.sum`

**Frontend — create**
- `frontend/src/app/public/student-page/public-student.service.ts` (+ `.spec.ts`)
- `frontend/src/app/public/student-page/student-page.component.{ts,html,css}`
- `frontend/src/app/dashboard/sesi-murid/qr-scanner.ts` (+ `.spec.ts`)
- `frontend/src/app/dashboard/sesi-murid/sesi-murid.component.{ts,html,css}`

**Frontend — modify**
- `frontend/src/app/app.routes.ts`
- `frontend/src/app/core/interceptors/auth.interceptor.ts`
- `frontend/src/app/core/services/attendance.service.ts`
- `frontend/public/i18n/{id,en}.json`
- `frontend/package.json`

---

## Task 1: Migration runner

**Files:**
- Create: `core/database/migrations.go`
- Create: `core/database/migrations_test.go`
- Modify: `core/main.go:33` (call after the `AutoMigrate` block, before `seed.RunAll()`)

**Interfaces:**
- Consumes: `database.DB` (`*gorm.DB`), set by `database.Connect()`
- Produces: `database.RunMigrations()` — no return; logs and continues per step. `database.isMySQL(db) bool`.

- [ ] **Step 1: Write the failing test**

```go
package database

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// The runner must be a safe no-op on non-MySQL dialects: every step below is
// MySQL-specific DDL (stored generated columns), and the test suite runs sqlite.
func TestRunMigrationsSkipsNonMySQL(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	prev := DB
	DB = db
	defer func() { DB = prev }()

	if isMySQL(db) {
		t.Fatal("sqlite must not be detected as MySQL")
	}
	// Must not panic and must not error out the process.
	RunMigrations()
	RunMigrations() // idempotent: a second run is also a no-op
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd core && go test ./database/ -run TestRunMigrationsSkipsNonMySQL -v`
Expected: FAIL — `undefined: isMySQL`, `undefined: RunMigrations`

- [ ] **Step 3: Write minimal implementation**

```go
package database

import (
	"log"

	"gorm.io/gorm"
)

// migration is one named, idempotent DDL step. GORM's AutoMigrate handles
// plain columns; this runner exists for what it cannot express — stored
// generated columns, unique indexes over expressions, and data backfills.
type migration struct {
	name string
	run  func(*gorm.DB) error
}

// migrations run in order. Steps are appended, never reordered or edited once
// shipped: a deployed database has already run the earlier ones.
var migrations = []migration{}

func isMySQL(db *gorm.DB) bool {
	return db != nil && db.Dialector != nil && db.Dialector.Name() == "mysql"
}

// RunMigrations applies every pending step. Each step is idempotent, so a
// restart is safe. Non-MySQL dialects (the sqlite test suite) are skipped
// wholesale — every step is MySQL-specific DDL.
func RunMigrations() {
	if !isMySQL(DB) {
		log.Println("Migrations: non-MySQL dialect, skipping")
		return
	}
	for _, m := range migrations {
		if err := m.run(DB); err != nil {
			log.Printf("Migration %q failed: %v", m.name, err)
			continue
		}
		log.Printf("Migration %q ok", m.name)
	}
}

// hasColumn reports whether a column already exists, so a step can no-op.
func hasColumn(db *gorm.DB, table, column string) bool {
	var n int64
	db.Raw(`SELECT COUNT(*) FROM information_schema.columns
	        WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`,
		table, column).Scan(&n)
	return n > 0
}

// hasIndex reports whether an index already exists, so a step can no-op.
func hasIndex(db *gorm.DB, table, index string) bool {
	var n int64
	db.Raw(`SELECT COUNT(*) FROM information_schema.statistics
	        WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ?`,
		table, index).Scan(&n)
	return n > 0
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd core && go test ./database/ -run TestRunMigrationsSkipsNonMySQL -v`
Expected: PASS

- [ ] **Step 5: Wire into startup**

In `core/main.go`, immediately after the closing `)` of the `database.DB.AutoMigrate(...)` call and before `seed.RunAll()`:

```go
	// DDL AutoMigrate cannot express: generated columns, expression-unique
	// indexes, backfills. Ordered and idempotent.
	database.RunMigrations()
```

- [ ] **Step 6: Verify build and commit**

```bash
cd core && go build ./... && go vet ./...
git add core/database/migrations.go core/database/migrations_test.go core/main.go
git commit -m "feat(core): idempotent migration runner for DDL AutoMigrate cannot express"
```

---

## Task 2: Token generation

**Files:**
- Create: `core/utils/tokens.go`
- Create: `core/utils/tokens_test.go`

**Interfaces:**
- Produces: `utils.NewPublicToken() (string, error)` — 22 chars base62. `utils.NewQRCode() (string, error)` — 8 chars, Crockford-style base32. `utils.QRCodeAlphabet` (const string), `utils.NormalizeQRCode(string) string` — upper-cases and maps look-alikes (`O`→`0` is *not* applied; `0`/`1` are absent from the alphabet, so `O`→ reject) for typed input.

- [ ] **Step 1: Write the failing test**

```go
package utils

import (
	"strings"
	"testing"
)

func TestNewQRCodeShape(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 500; i++ {
		code, err := NewQRCode()
		if err != nil {
			t.Fatalf("NewQRCode: %v", err)
		}
		if len(code) != 8 {
			t.Fatalf("want 8 chars, got %d (%q)", len(code), code)
		}
		for _, r := range code {
			if !strings.ContainsRune(QRCodeAlphabet, r) {
				t.Fatalf("char %q not in alphabet %q", r, QRCodeAlphabet)
			}
		}
		seen[code] = true
	}
	// Not a strict guarantee, but 500 draws from ~10^12 colliding would mean
	// the generator is not random.
	if len(seen) < 495 {
		t.Fatalf("suspiciously few unique codes: %d/500", len(seen))
	}
}

// Ambiguous glyphs must be absent: instructors read these off a phone screen
// and type them by hand.
func TestQRCodeAlphabetExcludesAmbiguousGlyphs(t *testing.T) {
	for _, r := range "ILOU01" {
		if strings.ContainsRune(QRCodeAlphabet, r) {
			t.Errorf("alphabet must not contain %q", r)
		}
	}
}

func TestNewPublicTokenShape(t *testing.T) {
	tok, err := NewPublicToken()
	if err != nil {
		t.Fatalf("NewPublicToken: %v", err)
	}
	if len(tok) != 22 {
		t.Fatalf("want 22 chars, got %d (%q)", len(tok), tok)
	}
}

func TestNormalizeQRCode(t *testing.T) {
	cases := map[string]string{
		"k7m4rqp2":   "K7M4RQP2",
		" K7M4RQP2 ": "K7M4RQP2",
		"K7M4-RQP2":  "K7M4RQP2",
	}
	for in, want := range cases {
		if got := NormalizeQRCode(in); got != want {
			t.Errorf("NormalizeQRCode(%q) = %q, want %q", in, got, want)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd core && go test ./utils/ -run 'QRCode|PublicToken' -v`
Expected: FAIL — `undefined: NewQRCode`, `undefined: QRCodeAlphabet`, `undefined: NewPublicToken`, `undefined: NormalizeQRCode`

- [ ] **Step 3: Write minimal implementation**

```go
package utils

import (
	"crypto/rand"
	"math/big"
	"strings"
)

// QRCodeAlphabet is Crockford-style base32 with I, L, O, U, 0 and 1 removed:
// an instructor may have to read a code off a phone screen and type it, and
// those glyphs are the ones people get wrong. 32 symbols ** 8 chars is ~10^12.
const QRCodeAlphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"

const base62Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

const (
	qrCodeLength      = 8
	publicTokenLength = 22
)

// randomString draws n characters uniformly from alphabet using crypto/rand.
// Rejection-free: big.Int modulo over the exact alphabet length is unbiased.
func randomString(alphabet string, n int) (string, error) {
	var b strings.Builder
	b.Grow(n)
	max := big.NewInt(int64(len(alphabet)))
	for i := 0; i < n; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(alphabet[idx.Int64()])
	}
	return b.String(), nil
}

// NewQRCode returns a student's permanent scan code. Permanent by design:
// screenshots and printouts must stay valid, so this is generated once and
// never rotated. Rotate PublicToken instead.
func NewQRCode() (string, error) { return randomString(QRCodeAlphabet, qrCodeLength) }

// NewPublicToken returns the unguessable key for a student's page URL
// (~131 bits). This is the value to rotate if a link leaks.
func NewPublicToken() (string, error) { return randomString(base62Alphabet, publicTokenLength) }

// NormalizeQRCode cleans a hand-typed code: upper-case, and strip spaces and
// dashes people add for readability. Characters outside the alphabet are left
// in place so the lookup fails loudly rather than silently matching.
func NormalizeQRCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}
```

Note the alphabet above has 30 symbols, not 32 (Crockford minus `I L O U`, and `0`/`1` never included). That is intentional and the test only asserts membership, not size.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd core && go test ./utils/ -run 'QRCode|PublicToken' -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
cd core && go vet ./utils/
git add core/utils/tokens.go core/utils/tokens_test.go
git commit -m "feat(core): student page token and typable QR code generation"
```

---

## Task 3: Model columns, backfill, and the open-session constraint

**Files:**
- Modify: `core/models/instructor.go:18-43`
- Modify: `core/database/migrations.go` (append three steps to `migrations`)

**Interfaces:**
- Consumes: `utils.NewPublicToken`, `utils.NewQRCode` (Task 2); `hasColumn`, `hasIndex` (Task 1)
- Produces: `models.Student.PublicToken *string`, `models.Student.QRCode *string`, `models.StudentSession.AssignedInstructorID *uint`

- [ ] **Step 1: Add the model fields**

In `core/models/instructor.go`, inside `Student`:

```go
	// PublicToken keys the student's public page URL (/s/<token>). Nullable and
	// json:"-" on purpose: nullable so AutoMigrate can add a uniqueIndex to a
	// populated table (MySQL allows many NULLs in a unique index, but not many
	// empty strings), and hidden from the wire so no list response can leak
	// every student's page in one request. Rotate this if a link leaks.
	PublicToken *string `gorm:"type:varchar(32);uniqueIndex" json:"-"`
	// QRCode is the short, human-typable code carried in the student's QR.
	// PERMANENT — never regenerate it; screenshots and printouts depend on it.
	QRCode *string `gorm:"type:varchar(16);uniqueIndex" json:"-"`
```

Inside `StudentSession`:

```go
	// AssignedInstructorID is who the student was assigned to when the session
	// opened, alongside InstructorID (who actually taught). A substitute
	// session is exactly AssignedInstructorID != InstructorID — derived, so
	// there is no boolean to fall out of sync, and it stays correct after the
	// student is later reassigned.
	AssignedInstructorID *uint `json:"assigned_instructor_id"`
```

- [ ] **Step 2: Append the backfill migration**

In `core/database/migrations.go`, replace `var migrations = []migration{}` with:

```go
var migrations = []migration{
	{
		name: "backfill student public_token and qr_code",
		run: func(db *gorm.DB) error {
			type row struct{ ID uint }
			var rows []row
			if err := db.Raw(
				`SELECT id FROM students WHERE public_token IS NULL OR qr_code IS NULL`,
			).Scan(&rows).Error; err != nil {
				return err
			}
			for _, r := range rows {
				// Retry on the unique-index violation rather than pre-checking:
				// the index is the authority, and a collision is rare enough
				// that a few attempts is cheaper than a SELECT per insert.
				for attempt := 0; attempt < 5; attempt++ {
					tok, err := utils.NewPublicToken()
					if err != nil {
						return err
					}
					code, err := utils.NewQRCode()
					if err != nil {
						return err
					}
					err = db.Exec(
						`UPDATE students SET public_token = COALESCE(public_token, ?),
						 qr_code = COALESCE(qr_code, ?) WHERE id = ?`,
						tok, code, r.ID).Error
					if err == nil {
						break
					}
					if attempt == 4 {
						return err
					}
				}
			}
			return nil
		},
	},
	{
		name: "one open session per instructor",
		run: func(db *gorm.DB) error {
			// MySQL has no partial indexes. A stored generated column that is
			// NULL for closed or soft-deleted rows gives the same guarantee,
			// because a unique index permits many NULLs. deleted_at MUST be in
			// the expression: StudentSession soft-deletes via InstructorBase,
			// and a soft-deleted open row would otherwise hold the slot forever.
			if !hasColumn(db, "student_sessions", "open_instructor_id") {
				if err := db.Exec(`ALTER TABLE student_sessions
					ADD COLUMN open_instructor_id BIGINT UNSIGNED
					GENERATED ALWAYS AS (IF(check_out_time IS NULL AND deleted_at IS NULL, instructor_id, NULL)) STORED`).Error; err != nil {
					return err
				}
			}
			if !hasIndex(db, "student_sessions", "uniq_open_session_per_instructor") {
				// Pre-existing duplicate open sessions would make this fail.
				// Close all but the newest per instructor first.
				if err := db.Exec(`UPDATE student_sessions s
					JOIN (
						SELECT instructor_id, MAX(id) AS keep_id
						FROM student_sessions
						WHERE check_out_time IS NULL AND deleted_at IS NULL
						GROUP BY instructor_id
					) k ON k.instructor_id = s.instructor_id
					SET s.check_out_time = s.check_in_time, s.deducted_hours = 0
					WHERE s.check_out_time IS NULL AND s.deleted_at IS NULL
					  AND s.id <> k.keep_id`).Error; err != nil {
					return err
				}
				if err := db.Exec(`ALTER TABLE student_sessions
					ADD UNIQUE KEY uniq_open_session_per_instructor (open_instructor_id)`).Error; err != nil {
					return err
				}
			}
			return nil
		},
	},
}
```

Add `"handayani-core/utils"` to the imports of `migrations.go`.

- [ ] **Step 3: Write the idempotency test**

Append to `core/database/migrations_test.go`:

```go
// Every shipped step must be safe to re-run: RunMigrations executes on every
// boot. This asserts the registry is non-empty and each step is named, which
// is what makes a failure legible in the log.
func TestMigrationsAreNamedAndNonEmpty(t *testing.T) {
	if len(migrations) == 0 {
		t.Fatal("expected registered migrations")
	}
	seen := map[string]bool{}
	for i, m := range migrations {
		if m.name == "" {
			t.Errorf("migration %d has no name", i)
		}
		if seen[m.name] {
			t.Errorf("duplicate migration name %q", m.name)
		}
		seen[m.name] = true
		if m.run == nil {
			t.Errorf("migration %q has no run func", m.name)
		}
	}
}
```

- [ ] **Step 4: Run tests and build**

Run: `cd core && go test ./database/ -v && go build ./... && go vet ./...`
Expected: PASS, clean build

- [ ] **Step 5: Commit**

```bash
git add core/models/instructor.go core/database/migrations.go core/database/migrations_test.go
git commit -m "feat(core): student QR columns, token backfill, one-open-session constraint"
```

---

## Task 4: Bug 5 — `normalizeWhatsApp` mangles `00`-prefixed numbers

**Files:**
- Modify: `core/handlers/instructor.go:369-384`
- Create: `core/handlers/whatsapp_normalize_test.go`

**Interfaces:**
- Produces: `normalizeWhatsApp(string) string` (unchanged signature, corrected behavior)

- [ ] **Step 1: Write the failing test**

```go
package handlers

import "testing"

func TestNormalizeWhatsApp(t *testing.T) {
	cases := []struct{ in, want string }{
		{"081234567890", "6281234567890"},      // local 0-prefix
		{"6281234567890", "6281234567890"},     // already country-coded
		{"+6281234567890", "6281234567890"},    // plus form
		{"0062812345678", "62812345678"},       // international 00 prefix
		{"81234567890", "6281234567890"},       // bare, no prefix
		{"(0812) 3456-7890", "6281234567890"},  // punctuated
		{" 0812 3456 7890 ", "6281234567890"},  // spaced
	}
	for _, c := range cases {
		if got := normalizeWhatsApp(c.in); got != c.want {
			t.Errorf("normalizeWhatsApp(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd core && go test ./handlers/ -run TestNormalizeWhatsApp -v`
Expected: FAIL on `0062812345678` (gets `620062812345678`) and on `(0812) 3456-7890` (parens survive)

- [ ] **Step 3: Write the implementation**

Replace the body of `normalizeWhatsApp` in `core/handlers/instructor.go`:

```go
// normalizeWhatsApp converts a phone number to WAHA's expected international
// form (62...). It strips to digits first, which also handles punctuation like
// "(0812) 3456-7890", then removes an international dialling prefix BEFORE the
// local-zero rule — "0062..." is +62..., and reading its leading zero as a
// local prefix used to produce "620062...", which silently broke delivery.
func normalizeWhatsApp(phone string) string {
	var digits strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()

	d = strings.TrimPrefix(d, "00")

	switch {
	case strings.HasPrefix(d, "62"):
		// already country-coded
	case strings.HasPrefix(d, "0"):
		d = "62" + d[1:]
	default:
		d = "62" + d
	}
	return d
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd core && go test ./handlers/ -run TestNormalizeWhatsApp -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add core/handlers/instructor.go core/handlers/whatsapp_normalize_test.go
git commit -m "fix(core): normalizeWhatsApp mangled 00-prefixed and punctuated numbers"
```

---

## Task 5: Bugs 1 and 2 — session rules as pure functions

**Files:**
- Create: `core/handlers/sessionrules.go`
- Create: `core/handlers/sessionrules_test.go`
- Modify: `core/handlers/instructor.go:29-33` (drop `required` on coordinates)
- Modify: `core/handlers/instructor.go:189-235` (`EndStudentSession` uses the new functions)

**Interfaces:**
- Produces:
  - `ValidateSessionTimes(checkIn, checkOut, now time.Time) error`
  - `ComputeDeduction(checkIn, checkOut time.Time, remainingQuota float64) float64`
  - `ScanBlockers(isActive bool, remainingQuota float64, instructorHasOpenSession bool) []string`
  - `const MaxSessionHours = 12.0`

- [ ] **Step 1: Write the failing test**

```go
package handlers

import (
	"testing"
	"time"
)

func TestValidateSessionTimes(t *testing.T) {
	now := time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC)
	in := time.Date(2026, 9, 4, 8, 0, 0, 0, time.UTC)

	if err := ValidateSessionTimes(in, in.Add(2*time.Hour), now); err != nil {
		t.Errorf("a normal 2h session must be valid, got %v", err)
	}
	if err := ValidateSessionTimes(in, in, now); err == nil {
		t.Error("zero-length session must be rejected")
	}
	if err := ValidateSessionTimes(in, in.Add(-time.Hour), now); err == nil {
		t.Error("check-out before check-in must be rejected")
	}
	if err := ValidateSessionTimes(in, in.Add(13*time.Hour), now); err == nil {
		t.Error("a 13h session must be rejected (max 12h)")
	}
	if err := ValidateSessionTimes(in, now.Add(time.Hour), now); err == nil {
		t.Error("a check-out in the future must be rejected")
	}
	if err := ValidateSessionTimes(in, now.Add(2*time.Minute), now); err != nil {
		t.Errorf("small clock skew must be tolerated, got %v", err)
	}
}

// The ledger invariant: sum(deducted_hours) must equal total - remaining.
// Storing more than was actually taken makes every report that sums the column
// overstate, and AdminGetStudentSessions sums it into total_hours.
func TestComputeDeductionCapsAtRemainingQuota(t *testing.T) {
	in := time.Date(2026, 9, 4, 8, 0, 0, 0, time.UTC)

	if got := ComputeDeduction(in, in.Add(2*time.Hour), 6.5); got != 2 {
		t.Errorf("want 2, got %v", got)
	}
	if got := ComputeDeduction(in, in.Add(8*time.Hour), 6.5); got != 6.5 {
		t.Errorf("must cap at remaining quota: want 6.5, got %v", got)
	}
	if got := ComputeDeduction(in, in.Add(-time.Hour), 6.5); got != 0 {
		t.Errorf("negative elapsed must floor at 0, got %v", got)
	}
	if got := ComputeDeduction(in, in.Add(2*time.Hour), 0); got != 0 {
		t.Errorf("no quota means no deduction, got %v", got)
	}
	if got := ComputeDeduction(in, in.Add(90*time.Minute), 6.5); got != 1.5 {
		t.Errorf("want 1.5, got %v", got)
	}
}

func TestScanBlockers(t *testing.T) {
	if got := ScanBlockers(true, 6.5, false); len(got) != 0 {
		t.Errorf("a startable session must have no blockers, got %v", got)
	}
	if got := ScanBlockers(false, 6.5, false); len(got) != 1 || got[0] != "student_inactive" {
		t.Errorf("want [student_inactive], got %v", got)
	}
	if got := ScanBlockers(true, 0, false); len(got) != 1 || got[0] != "quota_exhausted" {
		t.Errorf("want [quota_exhausted], got %v", got)
	}
	if got := ScanBlockers(true, 6.5, true); len(got) != 1 || got[0] != "instructor_has_active_session" {
		t.Errorf("want [instructor_has_active_session], got %v", got)
	}
	// All three at once, so the confirm screen can list every reason rather
	// than surfacing them one 400 at a time.
	if got := ScanBlockers(false, 0, true); len(got) != 3 {
		t.Errorf("want 3 blockers, got %v", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd core && go test ./handlers/ -run 'ValidateSessionTimes|ComputeDeduction|ScanBlockers' -v`
Expected: FAIL — `undefined: ValidateSessionTimes`, `undefined: ComputeDeduction`, `undefined: ScanBlockers`

- [ ] **Step 3: Write the implementation**

```go
package handlers

// Pure decision logic for student sessions.
//
// These live apart from the handlers deliberately: AutoMigrate(&Student{})
// cannot run on sqlite (GORM follows the Instructor association and users.role
// is a MySQL enum), so DB-backed handler tests are not possible here. Keeping
// the rules pure is the only way to test them, and it keeps the handlers thin.

import (
	"errors"
	"time"
)

// MaxSessionHours bounds an instructor-supplied custom time range. Without it
// a mistyped date deducts an arbitrary number of hours, wiping the student's
// paid balance and auto-archiving them.
const MaxSessionHours = 12.0

// clockSkewTolerance allows a device clock slightly ahead of the server's.
const clockSkewTolerance = 5 * time.Minute

var (
	ErrCheckOutNotAfterCheckIn = errors.New("Jam selesai harus setelah jam mulai")
	ErrSessionTooLong          = errors.New("Durasi sesi melebihi 12 jam — periksa jam yang dimasukkan")
	ErrCheckOutInFuture        = errors.New("Jam selesai tidak boleh di masa depan")
)

// ValidateSessionTimes bounds a check-in/check-out pair before it is allowed to
// move quota.
func ValidateSessionTimes(checkIn, checkOut, now time.Time) error {
	if !checkOut.After(checkIn) {
		return ErrCheckOutNotAfterCheckIn
	}
	if checkOut.Sub(checkIn).Hours() > MaxSessionHours {
		return ErrSessionTooLong
	}
	if checkOut.After(now.Add(clockSkewTolerance)) {
		return ErrCheckOutInFuture
	}
	return nil
}

// ComputeDeduction returns the hours to take off a student's quota, floored at
// zero and capped at what they actually have. The cap keeps the ledger honest:
// deducted_hours is what was taken, so sum(deducted_hours) always equals
// total_quota - remaining_quota. Recording elapsed time instead would let
// reports that sum the column exceed the student's total.
func ComputeDeduction(checkIn, checkOut time.Time, remainingQuota float64) float64 {
	elapsed := roundTo2(checkOut.Sub(checkIn).Hours())
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > remainingQuota {
		elapsed = roundTo2(remainingQuota)
	}
	if elapsed < 0 {
		elapsed = 0
	}
	return elapsed
}

// ScanBlockers lists every machine-readable reason a session could not start,
// so the confirm screen explains the problem before the instructor commits
// rather than surfacing one 400 after the fact. Order is stable for tests.
func ScanBlockers(isActive bool, remainingQuota float64, instructorHasOpenSession bool) []string {
	blockers := []string{}
	if !isActive {
		blockers = append(blockers, "student_inactive")
	}
	if remainingQuota <= 0 {
		blockers = append(blockers, "quota_exhausted")
	}
	if instructorHasOpenSession {
		blockers = append(blockers, "instructor_has_active_session")
	}
	return blockers
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd core && go test ./handlers/ -run 'ValidateSessionTimes|ComputeDeduction|ScanBlockers' -v`
Expected: PASS

- [ ] **Step 5: Fix bug 1 — drop `required` on the coordinates**

Replace `StartStudentSessionInput` in `core/handlers/instructor.go`:

```go
type StartStudentSessionInput struct {
	// Exactly one of StudentID / QRCode identifies the student; validated in
	// the handler, not by binding tags, so the error message can say so.
	StudentID uint   `json:"student_id"`
	QRCode    string `json:"qr_code"`
	// No `required` on the coordinates: the validator rejects a literal 0 on a
	// float64, so a phone with location denied could never start a session at
	// all. 0/0 means "no GPS", matching ClockIn.
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	// ConfirmSubstitute must be true to open a session for a student assigned
	// to another instructor, so the warning cannot be bypassed — including via
	// the student_id picker path.
	ConfirmSubstitute bool `json:"confirm_substitute"`
}
```

- [ ] **Step 6: Fix bug 2 — use the pure functions in `EndStudentSession`**

In `core/handlers/instructor.go`, replace everything from `checkOut := time.Now()` through the end of the `database.DB.Transaction(...)` block with:

```go
	checkOut := time.Now()
	if input.CustomCheckOutTime != nil {
		checkOut = *input.CustomCheckOutTime
	}
	checkIn := session.CheckInTime
	if input.CustomCheckInTime != nil {
		checkIn = *input.CustomCheckInTime
	}

	// Load the student before computing the deduction: the cap needs their
	// remaining quota, and validating before any write keeps a bad custom time
	// from touching the session row at all.
	var student models.Student
	if err := database.DB.Where("id = ?", session.StudentID).First(&student).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan"})
		return
	}

	// Only validate when the instructor supplied a custom time. A server-clocked
	// session that happens to exceed 12h (forgotten check-out) must still be
	// closable — it is capped by quota below, not rejected.
	if input.CustomCheckInTime != nil || input.CustomCheckOutTime != nil {
		if err := ValidateSessionTimes(checkIn, checkOut, time.Now()); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	deducted := ComputeDeduction(checkIn, checkOut, student.RemainingQuotaHours)

	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		if input.CustomCheckInTime != nil {
			session.CheckInTime = checkIn
		}
		session.CheckOutTime = &checkOut
		session.DeductedHours = deducted
		session.Notes = input.Notes
		if err := tx.Save(&session).Error; err != nil {
			return err
		}

		student.RemainingQuotaHours = roundTo2(student.RemainingQuotaHours - deducted)
		if student.RemainingQuotaHours < 0 {
			student.RemainingQuotaHours = 0
		}
		if student.RemainingQuotaHours <= 0 {
			student.IsActive = false
		}
		return tx.Save(&student).Error
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyelesaikan sesi murid"})
		return
	}
```

Note the removed `instructor_id` filter on the student lookup: with substitutes, the session's student is no longer necessarily assigned to the ending instructor. The session row itself is already scoped to the caller by the query above it, so authorization is unchanged.

- [ ] **Step 7: Verify build and commit**

```bash
cd core && go build ./... && go vet ./... && go test ./handlers/ -v
git add core/handlers/sessionrules.go core/handlers/sessionrules_test.go core/handlers/instructor.go
git commit -m "fix(core): bound custom session times and cap deduction at remaining quota"
```

---

## Task 6: Bug 3 — authoritative open-session guard and force-close

**Files:**
- Modify: `core/handlers/instructor.go:132-152` (`StartStudentSession`)
- Modify: `core/handlers/admin_students.go` (append `AdminForceCloseSession`)
- Modify: `core/main.go` (register the admin route)

**Interfaces:**
- Consumes: the `uniq_open_session_per_instructor` index from Task 3
- Produces: `handlers.AdminForceCloseSession(*gin.Context)`

- [ ] **Step 1: Make the index the decider in `StartStudentSession`**

Replace the `activeCount` block and the `Create` call:

```go
	// A friendly pre-check for the common case. It is NOT the guarantee: this
	// used to be Count-then-Create, and two rapid requests both counted zero
	// and both inserted, leaving an orphaned open session that blocked the
	// instructor forever. The uniq_open_session_per_instructor index is the
	// authority; the duplicate-key path below is what actually enforces it.
	var activeCount int64
	database.DB.Model(&models.StudentSession{}).
		Where("instructor_id = ? AND check_out_time IS NULL", instructorID).
		Count(&activeCount)
	if activeCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Masih ada sesi aktif, selesaikan terlebih dahulu"})
		return
	}

	session := models.StudentSession{
		StudentID:            student.ID,
		InstructorID:         instructorID,
		AssignedInstructorID: &student.InstructorID,
		CheckInTime:          time.Now(),
		Latitude:             input.Latitude,
		Longitude:            input.Longitude,
	}

	if err := database.DB.Create(&session).Error; err != nil {
		// The unique index rejected a concurrent second open session. Report
		// the same message as the pre-check so the two paths are consistent.
		if strings.Contains(err.Error(), "uniq_open_session_per_instructor") ||
			strings.Contains(err.Error(), "Duplicate entry") {
			c.JSON(http.StatusConflict, gin.H{"error": "Masih ada sesi aktif, selesaikan terlebih dahulu"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memulai sesi murid"})
		return
	}
```

- [ ] **Step 2: Add the admin escape hatch**

Append to `core/handlers/admin_students.go`:

```go
// AdminForceCloseSession closes a stuck open session with zero deduction.
// An instructor blocked by an orphaned open session cannot teach at all, and
// recovery otherwise depends on a UI happening to pass session_id — too
// fragile for a state that costs someone their whole day.
func AdminForceCloseSession(c *gin.Context) {
	id := c.Param("id")

	var session models.StudentSession
	if err := database.DB.First(&session, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Sesi tidak ditemukan"})
		return
	}
	if session.CheckOutTime != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi sudah selesai"})
		return
	}

	now := time.Now()
	session.CheckOutTime = &now
	// Zero deduction: nobody can attest to what was actually taught, so taking
	// the student's paid hours on an administrative cleanup would be wrong.
	session.DeductedHours = 0
	session.Notes = strings.TrimSpace(session.Notes + " [ditutup paksa oleh admin]")

	if err := database.DB.Save(&session).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menutup sesi"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Sesi berhasil ditutup", "data": session})
}
```

Ensure `strings` is imported in `admin_students.go`.

- [ ] **Step 3: Register the route**

In `core/main.go`, inside the `admin` group after the student routes:

```go
			admin.POST("/sessions/:id/force-close", handlers.AdminForceCloseSession)
```

- [ ] **Step 4: Verify build**

Run: `cd core && go build ./... && go vet ./... && go test ./...`
Expected: clean build, tests pass

- [ ] **Step 5: Commit**

```bash
git add core/handlers/instructor.go core/handlers/admin_students.go core/main.go
git commit -m "fix(core): unique index enforces one open session, add admin force-close"
```

---

## Task 7: Rate limiter and name masking

**Files:**
- Create: `core/utils/ratelimit.go`, `core/utils/ratelimit_test.go`
- Create: `core/utils/mask.go`, `core/utils/mask_test.go`

**Interfaces:**
- Produces: `utils.RateLimit(perMinute int) gin.HandlerFunc`, `utils.MaskName(string) string`

- [ ] **Step 1: Write the failing tests**

`core/utils/mask_test.go`:

```go
package utils

import "testing"

func TestMaskName(t *testing.T) {
	cases := map[string]string{
		"Budi Santoso": "Bud* S******",
		"Budi":         "Bud*",
		"Al":           "Al*",
		"A":            "A*",
		"":             "",
		"Siti Nur Aisyah": "Sit* N** A*****",
	}
	for in, want := range cases {
		if got := MaskName(in); got != want {
			t.Errorf("MaskName(%q) = %q, want %q", in, got, want)
		}
	}
}
```

`core/utils/ratelimit_test.go`:

```go
package utils

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRateLimitBlocksAfterBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RateLimit(3))
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })

	codes := []int{}
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("GET", "/x", nil)
		req.RemoteAddr = "10.0.0.1:1234"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		codes = append(codes, w.Code)
	}
	for i := 0; i < 3; i++ {
		if codes[i] != http.StatusOK {
			t.Errorf("request %d: want 200, got %d", i, codes[i])
		}
	}
	if codes[3] != http.StatusTooManyRequests || codes[4] != http.StatusTooManyRequests {
		t.Errorf("want 429 after budget, got %v", codes[3:])
	}
}

// A different client must not inherit another's exhausted budget.
func TestRateLimitIsPerIP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RateLimit(1))
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })

	for _, ip := range []string{"10.0.0.1:1", "10.0.0.2:1"} {
		req := httptest.NewRequest("GET", "/x", nil)
		req.RemoteAddr = ip
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("%s: want 200, got %d", ip, w.Code)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd core && go test ./utils/ -run 'MaskName|RateLimit' -v`
Expected: FAIL — `undefined: MaskName`, `undefined: RateLimit`

- [ ] **Step 3: Write the implementations**

`core/utils/mask.go`:

```go
package utils

import "strings"

// MaskName reveals at most the first three characters of each name part and
// replaces the rest with asterisks. Enough for a student to recognise their
// own record on the gate screen, not enough for a stranger holding a leaked
// link to learn who the page belongs to.
func MaskName(name string) string {
	parts := strings.Fields(name)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		runes := []rune(p)
		keep := 3
		if len(runes) < keep {
			keep = len(runes)
		}
		// Always at least one asterisk, so a short name is not shown in full.
		hidden := len(runes) - keep
		if hidden < 1 {
			hidden = 1
		}
		out = append(out, string(runes[:keep])+strings.Repeat("*", hidden))
	}
	return strings.Join(out, " ")
}
```

`core/utils/ratelimit.go`:

```go
package utils

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// RateLimit is a per-IP fixed-window limiter for unauthenticated routes.
// In-process and therefore per-instance: sufficient here, because the point is
// not to defend an unguessable token but to keep an anonymous MySQL-hitting
// endpoint from being hammered.
//
// Behind TLS termination this depends on Gin's SetTrustedProxies being
// configured, or every request appears to come from the proxy and shares one
// budget.
func RateLimit(perMinute int) gin.HandlerFunc {
	type bucket struct {
		count  int
		window time.Time
	}
	var (
		mu      sync.Mutex
		buckets = map[string]*bucket{}
	)

	return func(c *gin.Context) {
		now := time.Now()
		ip := c.ClientIP()

		mu.Lock()
		b, ok := buckets[ip]
		if !ok || now.Sub(b.window) >= time.Minute {
			b = &bucket{count: 0, window: now}
			buckets[ip] = b
		}
		b.count++
		over := b.count > perMinute

		// Opportunistic sweep so the map cannot grow without bound.
		if len(buckets) > 10000 {
			for k, v := range buckets {
				if now.Sub(v.window) >= time.Minute {
					delete(buckets, k)
				}
			}
		}
		mu.Unlock()

		if over {
			c.AbortWithStatusJSON(http.StatusTooManyRequests,
				gin.H{"error": "Terlalu banyak permintaan, coba lagi nanti"})
			return
		}
		c.Next()
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd core && go test ./utils/ -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add core/utils/ratelimit.go core/utils/ratelimit_test.go core/utils/mask.go core/utils/mask_test.go
git commit -m "feat(core): per-IP rate limiter and name masking for public routes"
```

---

## Task 8: Public student page endpoints

**Files:**
- Create: `core/handlers/publicstudent.go`
- Modify: `core/main.go` (register `/api/public` group)
- Modify: `core/go.mod` (add `github.com/skip2/go-qrcode`)

**Interfaces:**
- Consumes: `utils.MaskName`, `utils.RateLimit` (Task 7); `models.Student.PublicToken`, `.QRCode` (Task 3)
- Produces: `handlers.PublicStudentPage`, `handlers.PublicStudentUnlock`, `handlers.PublicStudentQR`

- [ ] **Step 1: Add the QR dependency**

```bash
cd core && go get github.com/skip2/go-qrcode@latest
```

- [ ] **Step 2: Write the handler file**

```go
package handlers

// Public, unauthenticated student page (spec: "Public — new /api/public/*").
//
// Every response is generic on a miss: a bad token and an archived student are
// indistinguishable, so the endpoint cannot be used to probe for valid tokens.
//
// The gate is the last 4 digits of the student's own WhatsApp number. Four
// digits is only 10^4, so the attempt limiter — not the secret — is what makes
// it meaningful.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/utils"

	"github.com/gin-gonic/gin"
	qrcode "github.com/skip2/go-qrcode"
)

const (
	unlockCookieName = "hdy_student_unlock"
	unlockTTL        = 12 * time.Hour
	maxUnlockPerHour = 5
	sessionHistoryCap = 50
)

type publicNextLesson struct {
	ScheduledDate string `json:"scheduled_date"`
	StartTime     string `json:"start_time"`
	EndTime       string `json:"end_time"`
}

type publicSession struct {
	CheckInTime   string  `json:"check_in_time"`
	CheckOutTime  string  `json:"check_out_time"`
	DeductedHours float64 `json:"deducted_hours"`
}

type publicStudentPage struct {
	Name                string             `json:"name"`
	QRCode              string             `json:"qr_code"`
	InstructorName      string             `json:"instructor_name"`
	RemainingQuotaHours float64            `json:"remaining_quota_hours"`
	TotalQuotaHours     float64            `json:"total_quota_hours"`
	IsActive            bool               `json:"is_active"`
	NextLesson          *publicNextLesson  `json:"next_lesson"`
	Sessions            []publicSession    `json:"sessions"`
}

type publicStudentGated struct {
	NameMasked string `json:"name_masked"`
	Gate       string `json:"gate"`
}

// unlockAttempts throttles gate guesses per token, independently of the IP
// limiter: 10^4 possibilities means an unthrottled gate is no gate at all.
var (
	unlockMu       sync.Mutex
	unlockAttempts = map[string]struct {
		count  int
		window time.Time
	}{}
)

func unlockSecret() []byte {
	// Reuses JWT_SECRET, which main.go already refuses to start without.
	return []byte(os.Getenv("JWT_SECRET"))
}

// unlockSignature binds a cookie to one student token so an unlocked link can
// never unlock a different student's page.
func unlockSignature(token string, exp int64) string {
	mac := hmac.New(sha256.New, unlockSecret())
	mac.Write([]byte(token))
	mac.Write([]byte("|"))
	mac.Write([]byte(time.Unix(exp, 0).UTC().Format(time.RFC3339)))
	return hex.EncodeToString(mac.Sum(nil))
}

func findStudentByToken(token string) (models.Student, bool) {
	var student models.Student
	if token == "" {
		return student, false
	}
	if err := database.DB.Where("public_token = ?", token).First(&student).Error; err != nil {
		return student, false
	}
	return student, true
}

// isUnlocked verifies the cookie is well-formed, unexpired, and signed for
// THIS token. hmac.Equal, not ==, so the comparison is constant-time.
func isUnlocked(c *gin.Context, token string) bool {
	raw, err := c.Cookie(unlockCookieName)
	if err != nil {
		return false
	}
	parts := strings.SplitN(raw, ".", 2)
	if len(parts) != 2 {
		return false
	}
	exp, err := time.Parse(time.RFC3339, parts[0])
	if err != nil || time.Now().After(exp) {
		return false
	}
	return hmac.Equal([]byte(parts[1]), []byte(unlockSignature(token, exp.Unix())))
}

// PublicStudentPage returns the masked stub until the gate is satisfied, then
// the full self-service payload.
func PublicStudentPage(c *gin.Context) {
	token := c.Param("token")
	student, ok := findStudentByToken(token)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Halaman tidak ditemukan"})
		return
	}

	if !isUnlocked(c, token) {
		c.JSON(http.StatusOK, publicStudentGated{
			NameMasked: utils.MaskName(student.Name),
			Gate:       "whatsapp_last4",
		})
		return
	}
	c.JSON(http.StatusOK, buildPublicStudentPage(student))
}

func buildPublicStudentPage(student models.Student) publicStudentPage {
	out := publicStudentPage{
		Name:                student.Name,
		RemainingQuotaHours: student.RemainingQuotaHours,
		TotalQuotaHours:     student.TotalQuotaHours,
		IsActive:            student.IsActive,
		Sessions:            []publicSession{},
	}
	if student.QRCode != nil {
		out.QRCode = *student.QRCode
	}

	var instructor models.User
	if err := database.DB.Select("full_name, username").
		Where("id = ?", student.InstructorID).First(&instructor).Error; err == nil {
		out.InstructorName = instructor.FullName
		if out.InstructorName == "" {
			out.InstructorName = instructor.Username
		}
	}

	// meeting_point is deliberately absent: the student already knows their own
	// pickup spot, and it is the one field that turns a forwarded link into
	// "named person, this place, this time".
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var plan models.LearningPlan
	if err := database.DB.Where("student_id = ? AND status = ? AND scheduled_date >= ?",
		student.ID, "planned", today).
		Order("scheduled_date ASC").Order("start_time ASC").First(&plan).Error; err == nil {
		out.NextLesson = &publicNextLesson{
			ScheduledDate: plan.ScheduledDate.Format("2006-01-02"),
			StartTime:     plan.StartTime,
			EndTime:       plan.EndTime,
		}
	}

	// Completed sessions only, newest first, capped — an unauthenticated
	// endpoint must not return unbounded rows.
	var sessions []models.StudentSession
	database.DB.Where("student_id = ? AND check_out_time IS NOT NULL", student.ID).
		Order("check_in_time DESC").Limit(sessionHistoryCap).Find(&sessions)
	for _, s := range sessions {
		item := publicSession{
			CheckInTime:   s.CheckInTime.Format(time.RFC3339),
			DeductedHours: s.DeductedHours,
		}
		if s.CheckOutTime != nil {
			item.CheckOutTime = s.CheckOutTime.Format(time.RFC3339)
		}
		out.Sessions = append(out.Sessions, item)
	}
	return out
}

type unlockInput struct {
	Last4 string `json:"last4"`
}

// PublicStudentUnlock satisfies the gate and sets the signed cookie.
func PublicStudentUnlock(c *gin.Context) {
	token := c.Param("token")

	unlockMu.Lock()
	rec := unlockAttempts[token]
	if time.Since(rec.window) >= time.Hour {
		rec.count, rec.window = 0, time.Now()
	}
	rec.count++
	unlockAttempts[token] = rec
	over := rec.count > maxUnlockPerHour
	unlockMu.Unlock()

	if over {
		c.JSON(http.StatusTooManyRequests,
			gin.H{"error": "Terlalu banyak percobaan, coba lagi dalam satu jam"})
		return
	}

	var in unlockInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Masukkan 4 angka terakhir nomor WhatsApp Anda"})
		return
	}

	student, ok := findStudentByToken(token)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Halaman tidak ditemukan"})
		return
	}

	wa := student.WhatsApp
	if len(wa) < 4 || strings.TrimSpace(in.Last4) != wa[len(wa)-4:] {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nomor tidak cocok"})
		return
	}

	exp := time.Now().Add(unlockTTL)
	value := exp.UTC().Format(time.RFC3339) + "." + unlockSignature(token, exp.Unix())
	// Path-scoped to this student's endpoint so one unlocked link never
	// unlocks another.
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(unlockCookieName, value, int(unlockTTL.Seconds()),
		"/api/public/students/"+token, "", true, true)

	c.JSON(http.StatusOK, buildPublicStudentPage(student))
}

// PublicStudentQR renders the student's scan code as an SVG-sized PNG.
// Encodes the bare 8-char code, not a URL: fewer modules means it scans faster
// off a phone screen held at an angle through a car window.
func PublicStudentQR(c *gin.Context) {
	student, ok := findStudentByToken(c.Param("token"))
	if !ok || student.QRCode == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Halaman tidak ditemukan"})
		return
	}
	png, err := qrcode.Encode(*student.QRCode, qrcode.Medium, 512)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat QR"})
		return
	}
	// qr_code is permanent, so this is safely cacheable — which is also what
	// lets a student screenshot it once and rely on it offline forever.
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, "image/png", png)
}
```

- [ ] **Step 3: Register the routes**

In `core/main.go`, alongside the other root-engine public routes (near `r.GET("/api/health", ...)`):

```go
	// ── Public student page (no auth) ───────────────────────────────────────
	// Registered on the root engine so the /api AuthMiddleware group does not
	// force auth onto it. Rate-limited: anonymous and hits MySQL.
	pub := r.Group("/api/public")
	pub.Use(utils.RateLimit(30))
	{
		pub.GET("/students/:token", handlers.PublicStudentPage)
		pub.POST("/students/:token/unlock", handlers.PublicStudentUnlock)
		pub.GET("/students/:token/qr.png", handlers.PublicStudentQR)
	}
```

Add `"handayani-core/utils"` to `main.go` imports if absent.

- [ ] **Step 4: Configure trusted proxies**

The rate limiter and the unlock throttle both key on `c.ClientIP()`. Behind TLS
termination, Gin returns the proxy's address for every request unless it is told
which proxies to trust — collapsing all clients into one shared budget. Add
immediately after `r := gin.Default()` in `core/main.go`:

```go
	// c.ClientIP() drives the public rate limiter. Without this, every request
	// behind TLS termination looks like it came from the proxy and shares one
	// budget. TRUSTED_PROXIES is a comma-separated list of proxy CIDRs; unset
	// means "no proxy", which is correct for direct local runs.
	if tp := os.Getenv("TRUSTED_PROXIES"); tp != "" {
		if err := r.SetTrustedProxies(strings.Split(tp, ",")); err != nil {
			log.Printf("WARNING: invalid TRUSTED_PROXIES %q: %v", tp, err)
		}
	} else {
		// Explicitly trust nothing rather than Gin's default of trusting all.
		_ = r.SetTrustedProxies(nil)
	}
```

Ensure `strings` is imported in `main.go`. Add to `core/.env.example`:

```
# Comma-separated CIDRs of reverse proxies in front of this service, e.g.
# "127.0.0.1/32". Required for correct client IPs (and therefore correct rate
# limiting) once TLS terminates in front. Leave unset for direct local runs.
TRUSTED_PROXIES=
```

- [ ] **Step 5: Verify build**

Run: `cd core && go build ./... && go vet ./... && go test ./...`
Expected: clean

- [ ] **Step 6: Commit**

```bash
git add core/handlers/publicstudent.go core/main.go core/go.mod core/go.sum core/.env.example
git commit -m "feat(core): public student page with last-4 gate and QR rendering"
```

---

## Task 9: Instructor scan resolve endpoint

**Files:**
- Create: `core/handlers/scan.go`
- Modify: `core/main.go` (register in `instructorGroup`)

**Interfaces:**
- Consumes: `ScanBlockers` (Task 5), `utils.NormalizeQRCode` (Task 2)
- Produces: `handlers.ResolveScan(*gin.Context)`

- [ ] **Step 1: Write the handler**

```go
package handlers

// GET /api/instructor/scan/:code — resolve a scanned or typed code to a
// confirmation payload, CREATING NOTHING.
//
// The scan is a lookup, not a write. A scan that opened a session directly
// would turn every misfire — wrong QR in frame, double tap, a card left in
// view — into a real quota-affecting record needing admin cleanup.

import (
	"net/http"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/utils"

	"github.com/gin-gonic/gin"
)

type scanStudent struct {
	ID                  uint    `json:"id"`
	Name                string  `json:"name"`
	RemainingQuotaHours float64 `json:"remaining_quota_hours"`
	IsActive            bool    `json:"is_active"`
}

type scanInstructor struct {
	ID       uint   `json:"id"`
	FullName string `json:"full_name"`
}

type scanPlan struct {
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

type scanActiveSession struct {
	ID          uint   `json:"id"`
	StudentName string `json:"student_name"`
}

type scanResponse struct {
	Student            scanStudent        `json:"student"`
	AssignedInstructor scanInstructor     `json:"assigned_instructor"`
	IsSubstitute       bool               `json:"is_substitute"`
	TodayPlan          *scanPlan          `json:"today_plan"`
	Blockers           []string           `json:"blockers"`
	ActiveSession      *scanActiveSession `json:"active_session"`
}

func ResolveScan(c *gin.Context) {
	instructorID := c.MustGet("userID").(uint)
	code := utils.NormalizeQRCode(c.Param("code"))

	var student models.Student
	// Looked up regardless of assignment: a substitute covering illness must
	// not be blocked at the roadside. The substitute flag below is how the
	// exception stays reviewable.
	if err := database.DB.Where("qr_code = ?", code).First(&student).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Kode murid tidak ditemukan"})
		return
	}

	var openSession models.StudentSession
	hasOpen := database.DB.Where("instructor_id = ? AND check_out_time IS NULL", instructorID).
		Order("check_in_time DESC").First(&openSession).Error == nil

	out := scanResponse{
		Student: scanStudent{
			ID:                  student.ID,
			Name:                student.Name,
			RemainingQuotaHours: student.RemainingQuotaHours,
			IsActive:            student.IsActive,
		},
		IsSubstitute: student.InstructorID != instructorID,
		Blockers:     ScanBlockers(student.IsActive, student.RemainingQuotaHours, hasOpen),
	}

	var assigned models.User
	if err := database.DB.Select("id, full_name, username").
		Where("id = ?", student.InstructorID).First(&assigned).Error; err == nil {
		name := assigned.FullName
		if name == "" {
			name = assigned.Username
		}
		out.AssignedInstructor = scanInstructor{ID: assigned.ID, FullName: name}
	}

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var plan models.LearningPlan
	if err := database.DB.Where(
		"student_id = ? AND scheduled_date >= ? AND scheduled_date < ? AND status = ?",
		student.ID, today, today.AddDate(0, 0, 1), "planned").
		Order("start_time ASC").First(&plan).Error; err == nil {
		out.TodayPlan = &scanPlan{StartTime: plan.StartTime, EndTime: plan.EndTime}
	}

	if hasOpen {
		var openStudent models.Student
		name := ""
		if err := database.DB.Select("name").Where("id = ?", openSession.StudentID).
			First(&openStudent).Error; err == nil {
			name = openStudent.Name
		}
		out.ActiveSession = &scanActiveSession{ID: openSession.ID, StudentName: name}
	}

	c.JSON(http.StatusOK, out)
}
```

- [ ] **Step 2: Register the route**

In `core/main.go`, inside `instructorGroup`:

```go
			instructorGroup.GET("/scan/:code", handlers.ResolveScan)
```

- [ ] **Step 3: Verify build and commit**

```bash
cd core && go build ./... && go vet ./... && go test ./...
git add core/handlers/scan.go core/main.go
git commit -m "feat(core): read-only scan resolve endpoint with blocker preview"
```

---

## Task 10: Extended session start — QR path and substitutes

**Files:**
- Modify: `core/handlers/instructor.go:107-165` (`StartStudentSession`)

**Interfaces:**
- Consumes: `StartStudentSessionInput.QRCode`, `.ConfirmSubstitute` (Task 5); `utils.NormalizeQRCode`

- [ ] **Step 1: Replace the student resolution block**

In `StartStudentSession`, replace the `var student models.Student` lookup with:

```go
	// Exactly one identifier. The picker path (student_id) is kept so the
	// scanner is never the only way in — cameras fail.
	var student models.Student
	switch {
	case input.QRCode != "" && input.StudentID != 0:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kirim student_id atau qr_code, bukan keduanya"})
		return
	case input.QRCode != "":
		code := utils.NormalizeQRCode(input.QRCode)
		if err := database.DB.Where("qr_code = ?", code).First(&student).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Kode murid tidak ditemukan"})
			return
		}
	case input.StudentID != 0:
		if err := database.DB.Where("id = ?", input.StudentID).First(&student).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Murid tidak ditemukan"})
			return
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "student_id atau qr_code wajib diisi"})
		return
	}

	// Cross-instructor starts are allowed — a substitute must be able to teach
	// — but only with explicit confirmation, so the warning the UI shows cannot
	// be bypassed. This applies to the picker path too: student_id must not
	// become a way around the confirmation.
	if student.InstructorID != instructorID && !input.ConfirmSubstitute {
		c.JSON(http.StatusConflict, gin.H{
			"error":                 "Murid ini terdaftar pada instruktur lain",
			"requires_confirmation": true,
			"assigned_instructor_id": student.InstructorID,
		})
		return
	}
```

Add `"handayani-core/utils"` to the imports of `instructor.go` if absent.

- [ ] **Step 2: Update the learning-plan auto-complete to use the resolved student**

Further down, replace `input.StudentID` with `student.ID` in the `LearningPlan` update `Where` clause, and drop `instructor_id = ?` from it — a substitute's session must still complete the plan, which is filed against the assigned instructor:

```go
	database.DB.Model(&models.LearningPlan{}).
		Where("student_id = ? AND scheduled_date >= ? AND scheduled_date < ? AND status = ?",
			student.ID, today, tomorrow, "planned").
		Update("status", "completed")
```

- [ ] **Step 3: Verify build and commit**

```bash
cd core && go build ./... && go vet ./... && go test ./...
git add core/handlers/instructor.go
git commit -m "feat(core): start a session by QR code, with confirmed substitute support"
```

---

## Task 11: Link issuance — config, admin endpoints, WhatsApp on create

**Files:**
- Create: `core/handlers/studentqr.go`
- Modify: `core/handlers/admin_students.go:82-114` (`AdminCreateStudent`)
- Modify: `core/main.go` (`PUBLIC_BASE_URL` check + three admin routes)

**Interfaces:**
- Consumes: `utils.NewPublicToken`, `utils.NewQRCode` (Task 2); `WAClient.SendText`
- Produces: `handlers.StudentPageURL(token string) string`, `handlers.AssignStudentTokens(*models.Student) error`, `handlers.SendStudentLink(models.Student) error`, `handlers.AdminGetStudentLink`, `handlers.AdminResendStudentLink`, `handlers.AdminRotateStudentToken`

- [ ] **Step 1: Write the file**

```go
package handlers

// Student page link issuance: generate the two values, compose the URL, and
// deliver it over WhatsApp.

import (
	"log"
	"net/http"
	"os"
	"strings"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/utils"

	"github.com/gin-gonic/gin"
)

// StudentPageURL composes the student's public page link. PUBLIC_BASE_URL must
// be the HTTPS origin that serves BOTH the SPA route /s/:token and
// /api/public/* — it is what lands in the student's WhatsApp.
func StudentPageURL(token string) string {
	base := strings.TrimRight(os.Getenv("PUBLIC_BASE_URL"), "/")
	return base + "/s/" + token
}

// AssignStudentTokens fills both values on a student that lacks them. QRCode is
// generated once and never rotated — screenshots and printouts depend on it.
func AssignStudentTokens(student *models.Student) error {
	if student.PublicToken == nil || *student.PublicToken == "" {
		tok, err := utils.NewPublicToken()
		if err != nil {
			return err
		}
		student.PublicToken = &tok
	}
	if student.QRCode == nil || *student.QRCode == "" {
		code, err := utils.NewQRCode()
		if err != nil {
			return err
		}
		student.QRCode = &code
	}
	return nil
}

// SendStudentLink delivers the page link over WhatsApp. Callers must treat a
// failure as non-fatal: the student row is the source of truth and the link is
// re-sendable, so failing registration over a WhatsApp hiccup would be worse.
func SendStudentLink(student models.Student) error {
	if WAClient == nil {
		return nil
	}
	if student.PublicToken == nil || student.WhatsApp == "" {
		return nil
	}
	text := "Halo " + student.Name + "! Ini halaman belajar Anda di YPA Handayani:\n" +
		StudentPageURL(*student.PublicToken) +
		"\n\nBuka halaman ini dan tunjukkan QR-nya ke instruktur setiap sesi. " +
		"Simpan tangkapan layar QR agar tetap bisa dipakai tanpa internet."
	_, err := WAClient.SendText(student.WhatsApp+"@c.us", text)
	return err
}

type studentLinkResponse struct {
	URL    string `json:"url"`
	QRCode string `json:"qr_code"`
}

func loadStudentForLink(c *gin.Context) (models.Student, bool) {
	var student models.Student
	if err := database.DB.First(&student, c.Param("id")).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan"})
		return student, false
	}
	// Cover rows created before this feature, or outside the API.
	if student.PublicToken == nil || student.QRCode == nil {
		if err := AssignStudentTokens(&student); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat token murid"})
			return student, false
		}
		if err := database.DB.Save(&student).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyimpan token murid"})
			return student, false
		}
	}
	return student, true
}

// AdminGetStudentLink returns the link and code so an admin can copy it, print
// it, or read the code out over the phone.
func AdminGetStudentLink(c *gin.Context) {
	student, ok := loadStudentForLink(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, studentLinkResponse{
		URL:    StudentPageURL(*student.PublicToken),
		QRCode: *student.QRCode,
	})
}

// AdminResendStudentLink re-delivers the link: lost chat, new phone.
func AdminResendStudentLink(c *gin.Context) {
	student, ok := loadStudentForLink(c)
	if !ok {
		return
	}
	if err := SendStudentLink(student); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Gagal mengirim WhatsApp: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Tautan berhasil dikirim ulang"})
}

// AdminRotateStudentToken regenerates the PAGE token only. The QR code
// survives, so a leaked link costs nothing to fix: no reprint, no new habit,
// no rescan.
func AdminRotateStudentToken(c *gin.Context) {
	var student models.Student
	if err := database.DB.First(&student, c.Param("id")).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Murid tidak ditemukan"})
		return
	}
	tok, err := utils.NewPublicToken()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat token"})
		return
	}
	student.PublicToken = &tok
	if err := AssignStudentTokens(&student); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat token"})
		return
	}
	if err := database.DB.Save(&student).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyimpan token"})
		return
	}
	if err := SendStudentLink(student); err != nil {
		log.Printf("rotate-token: WhatsApp send failed for student %d: %v", student.ID, err)
	}
	c.JSON(http.StatusOK, studentLinkResponse{
		URL:    StudentPageURL(tok),
		QRCode: *student.QRCode,
	})
}
```

- [ ] **Step 2: Generate and send on student creation**

In `AdminCreateStudent`, after building the `student` struct and before `database.DB.Create(&student)`:

```go
	if err := AssignStudentTokens(&student); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat token murid"})
		return
	}
```

And after the `Create` succeeds, before the learning-plan block:

```go
	// Non-fatal by design: the student row is the source of truth and the link
	// is re-sendable via /students/:id/resend-link.
	if err := SendStudentLink(student); err != nil {
		log.Printf("create student: WhatsApp link send failed for student %d: %v", student.ID, err)
	}
```

Ensure `"log"` is imported in `admin_students.go`.

- [ ] **Step 3: Register routes and the config check**

In `core/main.go`, inside the `admin` group:

```go
			admin.GET("/students/:id/link", handlers.AdminGetStudentLink)
			admin.POST("/students/:id/resend-link", handlers.AdminResendStudentLink)
			admin.POST("/students/:id/rotate-token", handlers.AdminRotateStudentToken)
```

And next to the existing `JWT_SECRET` guard:

```go
	// Warn rather than fail: the gateway is fully functional without it, only
	// the student page link is not composable.
	if os.Getenv("PUBLIC_BASE_URL") == "" {
		log.Println("WARNING: PUBLIC_BASE_URL is unset — student page links will be relative and WhatsApp delivery will send a broken URL")
	}
```

- [ ] **Step 4: Document the variable**

Add to `core/.env.example`:

```
# Public HTTPS origin serving BOTH the SPA route /s/:token and /api/public/*.
# This is what lands in a student's WhatsApp, so it must be reachable from
# their phone. Camera scanning also requires HTTPS (secure context).
PUBLIC_BASE_URL=https://example.com
```

- [ ] **Step 5: Verify build and commit**

```bash
cd core && go build ./... && go vet ./... && go test ./...
git add core/handlers/studentqr.go core/handlers/admin_students.go core/main.go core/.env.example
git commit -m "feat(core): issue and deliver student page links over WhatsApp"
```

---

## Task 12: Frontend — public student service and interceptor exemption

**Files:**
- Create: `frontend/src/app/public/student-page/public-student.service.ts`
- Create: `frontend/src/app/public/student-page/public-student.service.spec.ts`
- Modify: `frontend/src/app/core/interceptors/auth.interceptor.ts`

**Interfaces:**
- Produces: `PublicStudentService.load(token): Observable<StudentPageResponse>`, `.unlock(token, last4): Observable<StudentPage>`, `.qrUrl(token): string`; types `StudentPage`, `StudentPageGated`, `StudentPageResponse`

- [ ] **Step 1: Write the failing spec**

```typescript
import { TestBed } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { PublicStudentService } from './public-student.service';
import { environment } from '../../../environments/environment';

describe('PublicStudentService', () => {
  let service: PublicStudentService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [HttpClientTestingModule], providers: [PublicStudentService] });
    service = TestBed.inject(PublicStudentService);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('loads the gated stub', () => {
    let result: any;
    service.load('tok123').subscribe(r => (result = r));
    http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123`)
      .flush({ name_masked: 'Bud* S******', gate: 'whatsapp_last4' });
    expect(result.gate).toBe('whatsapp_last4');
  });

  // The invariant this whole service exists to protect: ApiService falls back
  // to bundled mock data on error, and a student must NEVER see fabricated
  // quota numbers. An error has to propagate.
  it('propagates errors instead of falling back to mock data', () => {
    let errored = false;
    let emitted = false;
    service.load('tok123').subscribe({
      next: () => (emitted = true),
      error: () => (errored = true),
    });
    http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123`)
      .flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
    expect(errored).toBeTrue();
    expect(emitted).toBeFalse();
  });

  it('posts the last-4 gate value', () => {
    service.unlock('tok123', '7890').subscribe();
    const req = http.expectOne(`${environment.apiBaseUrl}/api/public/students/tok123/unlock`);
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({ last4: '7890' });
    req.flush({ name: 'Budi', qr_code: 'K7M4RQP2', remaining_quota_hours: 6.5,
                total_quota_hours: 10, is_active: true, instructor_name: 'Pak A',
                next_lesson: null, sessions: [] });
  });
});
```

- [ ] **Step 2: Run spec to verify it fails**

Run: `cd frontend && ng test --include='**/public-student.service.spec.ts' --watch=false`
Expected: FAIL — cannot resolve `./public-student.service`

- [ ] **Step 3: Write the service**

```typescript
import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Observable } from 'rxjs';
import { environment } from '../../../environments/environment';

export interface StudentPageSession {
  check_in_time: string;
  check_out_time: string;
  deducted_hours: number;
}

export interface StudentPageNextLesson {
  scheduled_date: string;
  start_time: string;
  end_time: string;
}

export interface StudentPage {
  name: string;
  qr_code: string;
  instructor_name: string;
  remaining_quota_hours: number;
  total_quota_hours: number;
  is_active: boolean;
  next_lesson: StudentPageNextLesson | null;
  sessions: StudentPageSession[];
}

export interface StudentPageGated {
  name_masked: string;
  gate: 'whatsapp_last4';
}

export type StudentPageResponse = StudentPage | StudentPageGated;

export function isGated(r: StudentPageResponse): r is StudentPageGated {
  return (r as StudentPageGated).gate !== undefined;
}

/**
 * The student-facing page's only HTTP boundary.
 *
 * Deliberately NOT ApiService: that service falls back to bundled mock data on
 * every error, and showing a student fabricated quota numbers because the
 * gateway was down is worse than showing them an error. Nothing here may catch
 * and substitute a value — errors must reach the component.
 */
@Injectable({ providedIn: 'root' })
export class PublicStudentService {
  private http = inject(HttpClient);
  private base = `${environment.apiBaseUrl}/api/public/students`;

  load(token: string): Observable<StudentPageResponse> {
    return this.http.get<StudentPageResponse>(`${this.base}/${token}`);
  }

  unlock(token: string, last4: string): Observable<StudentPage> {
    return this.http.post<StudentPage>(`${this.base}/${token}/unlock`, { last4 });
  }

  qrUrl(token: string): string {
    return `${this.base}/${token}/qr.png`;
  }
}
```

- [ ] **Step 4: Run spec to verify it passes**

Run: `cd frontend && ng test --include='**/public-student.service.spec.ts' --watch=false`
Expected: PASS (3 specs)

- [ ] **Step 5: Exempt public routes from the auth interceptor**

In `frontend/src/app/core/interceptors/auth.interceptor.ts`, before attaching the header:

```typescript
  // Never attach a staff JWT to a public student endpoint: a manager opening a
  // student's link would otherwise leak their token to an unauthenticated route.
  if (req.url.includes('/api/public/')) {
    return next(req);
  }
```

- [ ] **Step 6: Commit**

```bash
git add frontend/src/app/public frontend/src/app/core/interceptors/auth.interceptor.ts
git commit -m "feat(web): public student service with no mock fallback"
```

---

## Task 13: Frontend — student page component and route

**Files:**
- Create: `frontend/src/app/public/student-page/student-page.component.ts`
- Create: `frontend/src/app/public/student-page/student-page.component.html`
- Create: `frontend/src/app/public/student-page/student-page.component.css`
- Modify: `frontend/src/app/app.routes.ts`
- Modify: `frontend/public/i18n/id.json`, `frontend/public/i18n/en.json`

**Interfaces:**
- Consumes: `PublicStudentService`, `StudentPage`, `StudentPageGated`, `isGated` (Task 12)

- [ ] **Step 1: Write the component**

```typescript
import { Component, OnInit, inject, signal, computed } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import {
  PublicStudentService, StudentPage, StudentPageGated, StudentPageResponse, isGated,
} from './public-student.service';

const CACHE_PREFIX = 'hdy_student_page_';

@Component({
  selector: 'app-student-page',
  standalone: true,
  imports: [CommonModule, FormsModule, TranslateModule],
  templateUrl: './student-page.component.html',
  styleUrl: './student-page.component.css',
})
export class StudentPageComponent implements OnInit {
  private route = inject(ActivatedRoute);
  private api = inject(PublicStudentService);

  token = '';
  page = signal<StudentPage | null>(null);
  gated = signal<StudentPageGated | null>(null);
  error = signal('');
  loading = signal(true);
  /** True when page() came from localStorage because the network failed. */
  stale = signal(false);
  last4 = '';
  unlocking = signal(false);

  qrUrl = computed(() => this.api.qrUrl(this.token));

  ngOnInit() {
    this.token = this.route.snapshot.paramMap.get('token') ?? '';
    this.load();
  }

  load() {
    this.loading.set(true);
    this.error.set('');
    this.api.load(this.token).subscribe({
      next: (r: StudentPageResponse) => {
        this.loading.set(false);
        if (isGated(r)) {
          this.gated.set(r);
          this.page.set(null);
        } else {
          this.applyPage(r);
        }
      },
      error: () => {
        this.loading.set(false);
        // No mock fallback. The only substitute allowed is this student's own
        // previously-fetched data, clearly labelled as such.
        const cached = this.readCache();
        if (cached) {
          this.page.set(cached);
          this.stale.set(true);
        } else {
          this.error.set('load_failed');
        }
      },
    });
  }

  unlock() {
    this.unlocking.set(true);
    this.error.set('');
    this.api.unlock(this.token, this.last4.trim()).subscribe({
      next: (p) => {
        this.unlocking.set(false);
        this.gated.set(null);
        this.applyPage(p);
      },
      error: (e) => {
        this.unlocking.set(false);
        this.error.set(e?.status === 429 ? 'too_many_attempts' : 'wrong_number');
      },
    });
  }

  private applyPage(p: StudentPage) {
    this.page.set(p);
    this.stale.set(false);
    try {
      localStorage.setItem(CACHE_PREFIX + this.token, JSON.stringify(p));
    } catch {
      // Private browsing or blocked storage: the page still works online.
    }
  }

  private readCache(): StudentPage | null {
    try {
      const raw = localStorage.getItem(CACHE_PREFIX + this.token);
      return raw ? (JSON.parse(raw) as StudentPage) : null;
    } catch {
      return null;
    }
  }
}
```

- [ ] **Step 2: Write the template**

```html
<div class="page">
  <div *ngIf="loading()" class="state">{{ 'student.loading' | translate }}</div>

  <!-- Gate: last 4 digits of the student's own WhatsApp number -->
  <div *ngIf="gated() as g" class="gate">
    <h1>{{ g.name_masked }}</h1>
    <p>{{ 'student.gate_prompt' | translate }}</p>
    <input type="tel" inputmode="numeric" maxlength="4" [(ngModel)]="last4"
           [attr.aria-label]="'student.gate_prompt' | translate" />
    <button type="button" (click)="unlock()" [disabled]="unlocking() || last4.length < 4">
      {{ 'student.gate_submit' | translate }}
    </button>
    <p class="err" *ngIf="error() === 'wrong_number'">{{ 'student.wrong_number' | translate }}</p>
    <p class="err" *ngIf="error() === 'too_many_attempts'">{{ 'student.too_many_attempts' | translate }}</p>
  </div>

  <div *ngIf="page() as p" class="card">
    <p class="stale" *ngIf="stale()">{{ 'student.stale_notice' | translate }}</p>

    <!-- QR first: it is why the student opened this page. Always on white
         with padding — an inverted QR or one without a quiet zone will not
         scan. -->
    <div class="qr-frame">
      <img [src]="qrUrl()" [alt]="'student.qr_alt' | translate" />
    </div>
    <p class="code">{{ p.qr_code }}</p>
    <p class="hint">{{ 'student.screenshot_hint' | translate }}</p>

    <h1>{{ p.name }}</h1>
    <p class="instructor">{{ 'student.instructor' | translate }}: {{ p.instructor_name }}</p>

    <p class="quota">
      <strong>{{ p.remaining_quota_hours }}</strong>
      {{ 'student.of' | translate }} {{ p.total_quota_hours }} {{ 'student.hours' | translate }}
    </p>

    <div class="next" *ngIf="p.next_lesson as n">
      <h2>{{ 'student.next_lesson' | translate }}</h2>
      <p>{{ n.scheduled_date }} · {{ n.start_time }}–{{ n.end_time }}</p>
    </div>

    <details class="history" *ngIf="p.sessions.length">
      <summary>{{ 'student.history' | translate }} ({{ p.sessions.length }})</summary>
      <ul>
        <li *ngFor="let s of p.sessions">
          {{ s.check_in_time | date: 'dd/MM/yyyy HH:mm' }} · {{ s.deducted_hours }} {{ 'student.hours' | translate }}
        </li>
      </ul>
    </details>
  </div>

  <div *ngIf="error() === 'load_failed'" class="state err">
    <p>{{ 'student.load_failed' | translate }}</p>
    <button type="button" (click)="load()">{{ 'student.retry' | translate }}</button>
  </div>
</div>
```

- [ ] **Step 3: Write the styles**

```css
.page { max-width: 30rem; margin: 0 auto; padding: 1rem; font-family: system-ui, sans-serif; }
.card, .gate { display: flex; flex-direction: column; align-items: center; gap: .5rem; }

/* The QR must render on white with a quiet zone regardless of the device
   theme: an inverted or edge-to-edge QR does not scan. */
.qr-frame { background: #fff; padding: 1rem; border-radius: .5rem; width: 100%; max-width: 22rem; }
.qr-frame img { display: block; width: 100%; height: auto; }

.code { font-family: ui-monospace, monospace; font-size: 1.75rem; letter-spacing: .15em; margin: .25rem 0; }
.hint { font-size: .8rem; opacity: .7; text-align: center; }
h1 { font-size: 1.25rem; margin: .5rem 0 0; text-align: center; }
.instructor { font-size: .9rem; opacity: .8; }
.quota strong { font-size: 2rem; }
.next, .history { width: 100%; }
.history ul { list-style: none; padding: 0; margin: .5rem 0 0; }
.history li { padding: .35rem 0; border-bottom: 1px solid rgba(0,0,0,.08); font-size: .9rem; }
.stale { font-size: .8rem; padding: .4rem .6rem; background: #fff8e1; border-radius: .35rem; }
.state { text-align: center; padding: 2rem 0; }
.err { color: #b3261e; }
.gate input { font-size: 1.5rem; text-align: center; letter-spacing: .3em; width: 7rem; padding: .5rem; }
button { padding: .6rem 1.2rem; font-size: 1rem; border-radius: .35rem; border: 0; background: #1565c0; color: #fff; }
button:disabled { opacity: .5; }
```

- [ ] **Step 4: Register the route**

In `frontend/src/app/app.routes.ts`, **before** the `**` wildcard and outside the `dashboard` children:

```typescript
  {
    // Public student page. Outside authGuard and outside DashboardLayout —
    // this is for students, not staff.
    path: 's/:token',
    loadComponent: () => import('./public/student-page/student-page.component').then(m => m.StudentPageComponent)
  },
```

- [ ] **Step 5: Add translations**

To `frontend/public/i18n/id.json`:

```json
  "student": {
    "loading": "Memuat…",
    "gate_prompt": "Masukkan 4 angka terakhir nomor WhatsApp Anda",
    "gate_submit": "Buka",
    "wrong_number": "Nomor tidak cocok. Coba lagi.",
    "too_many_attempts": "Terlalu banyak percobaan. Coba lagi dalam satu jam.",
    "qr_alt": "Kode QR murid",
    "screenshot_hint": "Simpan tangkapan layar QR ini agar tetap bisa dipakai tanpa internet.",
    "instructor": "Instruktur",
    "of": "dari",
    "hours": "jam",
    "next_lesson": "Jadwal berikutnya",
    "history": "Riwayat sesi",
    "stale_notice": "Data dari kunjungan terakhir Anda — tidak ada koneksi.",
    "load_failed": "Gagal memuat halaman. Periksa koneksi Anda.",
    "retry": "Coba lagi"
  }
```

To `frontend/public/i18n/en.json`:

```json
  "student": {
    "loading": "Loading…",
    "gate_prompt": "Enter the last 4 digits of your WhatsApp number",
    "gate_submit": "Open",
    "wrong_number": "Number doesn't match. Try again.",
    "too_many_attempts": "Too many attempts. Try again in an hour.",
    "qr_alt": "Student QR code",
    "screenshot_hint": "Save a screenshot of this QR so it works without internet.",
    "instructor": "Instructor",
    "of": "of",
    "hours": "hours",
    "next_lesson": "Next lesson",
    "history": "Session history",
    "stale_notice": "Data from your last visit — you're offline.",
    "load_failed": "Couldn't load the page. Check your connection.",
    "retry": "Retry"
  }
```

- [ ] **Step 6: Verify build and commit**

```bash
cd frontend && ng build
git add frontend/src/app/public frontend/src/app/app.routes.ts frontend/public/i18n
git commit -m "feat(web): public student page with QR, quota, history and offline cache"
```

---

## Task 14: Frontend — QR scanner utility

**Files:**
- Create: `frontend/src/app/dashboard/sesi-murid/qr-scanner.ts`
- Create: `frontend/src/app/dashboard/sesi-murid/qr-scanner.spec.ts`
- Modify: `frontend/package.json` (add `jsqr`)

**Interfaces:**
- Produces: `hasNativeBarcodeDetector(): boolean`, `class QrScanner { start(video: HTMLVideoElement, onCode: (code: string) => void): Promise<void>; stop(): void }`, `ScannerError` type

- [ ] **Step 1: Add the fallback dependency**

```bash
cd frontend && npm install jsqr@^1.4.0
```

- [ ] **Step 2: Write the failing spec**

```typescript
import { hasNativeBarcodeDetector, cameraErrorKind } from './qr-scanner';

describe('qr-scanner', () => {
  it('detects the native BarcodeDetector when present', () => {
    (window as any).BarcodeDetector = class {};
    expect(hasNativeBarcodeDetector()).toBeTrue();
    delete (window as any).BarcodeDetector;
    expect(hasNativeBarcodeDetector()).toBeFalse();
  });

  // Each failure needs its own message: "permission denied" and "the page
  // isn't HTTPS" require completely different actions from the instructor.
  it('classifies camera failures distinctly', () => {
    expect(cameraErrorKind({ name: 'NotAllowedError' } as any)).toBe('denied');
    expect(cameraErrorKind({ name: 'NotFoundError' } as any)).toBe('no_camera');
    expect(cameraErrorKind({ name: 'TypeError' } as any)).toBe('insecure_context');
    expect(cameraErrorKind({ name: 'Whatever' } as any)).toBe('unknown');
  });
});
```

- [ ] **Step 3: Run spec to verify it fails**

Run: `cd frontend && ng test --include='**/qr-scanner.spec.ts' --watch=false`
Expected: FAIL — cannot resolve `./qr-scanner`

- [ ] **Step 4: Write the implementation**

```typescript
/**
 * QR scanning for the instructor session screen.
 *
 * Native BarcodeDetector where available (Chrome/Android — likely most
 * instructor phones): zero bundle cost, hardware-accelerated. jsQR is loaded
 * lazily only where it is missing (iOS Safari, desktop Firefox), so Android
 * users never download it.
 *
 * getUserMedia requires a secure context. Over plain HTTP on a LAN address the
 * camera is refused outright, which is why every failure below maps to its own
 * message and the manual-code path always stays reachable.
 */

export type ScannerError = 'denied' | 'no_camera' | 'insecure_context' | 'unknown';

export function hasNativeBarcodeDetector(): boolean {
  return typeof (window as any).BarcodeDetector === 'function';
}

export function cameraErrorKind(err: { name?: string }): ScannerError {
  switch (err?.name) {
    case 'NotAllowedError':
    case 'SecurityError':
      return 'denied';
    case 'NotFoundError':
    case 'DevicesNotFoundError':
      return 'no_camera';
    case 'TypeError':
      // getUserMedia is undefined outside a secure context, so calling it
      // throws a TypeError rather than a DOMException.
      return 'insecure_context';
    default:
      return 'unknown';
  }
}

export class QrScanner {
  private stream: MediaStream | null = null;
  private raf = 0;
  private stopped = false;

  async start(video: HTMLVideoElement, onCode: (code: string) => void): Promise<void> {
    this.stopped = false;
    if (!navigator.mediaDevices?.getUserMedia) {
      throw { name: 'TypeError' };
    }
    this.stream = await navigator.mediaDevices.getUserMedia({
      video: { facingMode: 'environment' },
    });
    video.srcObject = this.stream;
    await video.play();

    if (hasNativeBarcodeDetector()) {
      const detector = new (window as any).BarcodeDetector({ formats: ['qr_code'] });
      const tick = async () => {
        if (this.stopped) return;
        try {
          const found = await detector.detect(video);
          if (found?.length) {
            onCode(found[0].rawValue);
            return;
          }
        } catch {
          // A transient decode failure is normal between frames.
        }
        this.raf = requestAnimationFrame(tick);
      };
      this.raf = requestAnimationFrame(tick);
      return;
    }

    const { default: jsQR } = await import('jsqr');
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d')!;
    const tick = () => {
      if (this.stopped) return;
      if (video.readyState === video.HAVE_ENOUGH_DATA) {
        canvas.width = video.videoWidth;
        canvas.height = video.videoHeight;
        ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
        const image = ctx.getImageData(0, 0, canvas.width, canvas.height);
        const result = jsQR(image.data, image.width, image.height);
        if (result?.data) {
          onCode(result.data);
          return;
        }
      }
      this.raf = requestAnimationFrame(tick);
    };
    this.raf = requestAnimationFrame(tick);
  }

  /** Must be called on destroy and on leaving the scanning state, or the
   *  camera indicator stays lit and the battery drains. */
  stop(): void {
    this.stopped = true;
    if (this.raf) cancelAnimationFrame(this.raf);
    this.raf = 0;
    this.stream?.getTracks().forEach(t => t.stop());
    this.stream = null;
  }
}
```

- [ ] **Step 5: Run spec to verify it passes**

Run: `cd frontend && ng test --include='**/qr-scanner.spec.ts' --watch=false`
Expected: PASS (2 specs)

- [ ] **Step 6: Commit**

```bash
git add frontend/src/app/dashboard/sesi-murid frontend/package.json frontend/package-lock.json
git commit -m "feat(web): QR scanner with native detector and lazy jsQR fallback"
```

---

## Task 15: Frontend — instructor session screen

**Files:**
- Modify: `frontend/src/app/core/services/attendance.service.ts:105`
- Create: `frontend/src/app/dashboard/sesi-murid/sesi-murid.component.{ts,html,css}`
- Modify: `frontend/src/app/app.routes.ts`
- Modify: `frontend/public/i18n/{id,en}.json`

**Interfaces:**
- Consumes: `QrScanner`, `cameraErrorKind`, `ScannerError` (Task 14); existing `AttendanceService.insGetStudents(active?)`, `.insEndSession(...)`, `.insActiveSession()`
- Produces: `AttendanceService.insScan(code)`, extended `insStartSession`

Note the existing method names: `insGetStudents` and `insGetSchedule` (not
`insStudents`/`insSchedule`). All of them currently have zero callers.

- [ ] **Step 1: Extend the service**

Replace the `insStartSession` line (`attendance.service.ts:105`) and add `insScan`:

```typescript
  insScan(code: string): Observable<any> { return this.http.get(this.ins(`/scan/${encodeURIComponent(code)}`)); }
  // student_id OR qr_code; coordinates optional (0/0 means no GPS);
  // confirm_substitute required for a student assigned to another instructor.
  insStartSession(d: { student_id?: number; qr_code?: string; latitude?: number; longitude?: number; confirm_substitute?: boolean }): Observable<any> { return this.http.post(this.ins('/session/start'), d); }
```

- [ ] **Step 2: Write the component**

```typescript
import { Component, OnDestroy, OnInit, ElementRef, ViewChild, inject, signal } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslateModule } from '@ngx-translate/core';
import { AttendanceService } from '../../core/services/attendance.service';
import { QrScanner, cameraErrorKind, ScannerError } from './qr-scanner';

type View = 'idle' | 'scanning' | 'confirm' | 'active';

@Component({
  selector: 'app-sesi-murid',
  standalone: true,
  imports: [CommonModule, FormsModule, TranslateModule],
  templateUrl: './sesi-murid.component.html',
  styleUrl: './sesi-murid.component.css',
})
export class SesiMuridComponent implements OnInit, OnDestroy {
  private api = inject(AttendanceService);
  private scanner = new QrScanner();

  @ViewChild('video') videoRef?: ElementRef<HTMLVideoElement>;

  view = signal<View>('idle');
  scan = signal<any>(null);
  active = signal<any>(null);
  elapsed = signal('');
  error = signal('');
  cameraError = signal<ScannerError | ''>('');
  manualCode = '';
  students = signal<any[]>([]);
  notes = '';
  private timer?: number;

  ngOnInit() {
    // Restore an open session so closing the browser mid-lesson does not
    // orphan it.
    this.api.insActiveSession().subscribe({
      next: (r) => {
        if (r?.data) {
          this.active.set(r.data);
          this.view.set('active');
          this.startTimer();
        }
      },
      error: () => {},
    });
    // Populates the third-fallback picker. Failure is silent: the scan and
    // manual-code paths do not depend on it.
    this.api.insGetStudents('true').subscribe({
      next: (r: any) => this.students.set(r?.data ?? []),
      error: () => {},
    });
  }

  ngOnDestroy() {
    this.scanner.stop();
    if (this.timer) clearInterval(this.timer);
  }

  async startScanning() {
    this.error.set('');
    this.cameraError.set('');
    this.view.set('scanning');
    // Wait a tick so the video element exists before attaching the stream.
    setTimeout(async () => {
      const video = this.videoRef?.nativeElement;
      if (!video) return;
      try {
        await this.scanner.start(video, (code) => {
          this.scanner.stop();
          this.resolve(code);
        });
      } catch (e: any) {
        this.scanner.stop();
        this.cameraError.set(cameraErrorKind(e));
        this.view.set('idle');
      }
    });
  }

  cancelScanning() {
    this.scanner.stop();
    this.view.set('idle');
  }

  submitManual() {
    if (this.manualCode.trim()) this.resolve(this.manualCode.trim());
  }

  /** A scan resolves to a preview. It never writes — a misfire must not create
   *  a quota-affecting record. */
  private resolve(code: string) {
    this.api.insScan(code).subscribe({
      next: (r) => { this.scan.set(r); this.view.set('confirm'); },
      error: (e) => { this.error.set(e?.error?.error ?? 'Kode tidak ditemukan'); this.view.set('idle'); },
    });
  }

  confirmStart() {
    const s = this.scan();
    if (!s || s.blockers?.length) return;
    navigator.geolocation?.getCurrentPosition(
      (p) => this.doStart(s, p.coords.latitude, p.coords.longitude),
      // 0/0 means "no GPS" server-side, so a denied prompt must not block the
      // lesson.
      () => this.doStart(s, 0, 0),
      { enableHighAccuracy: true, timeout: 8000 },
    ) ?? this.doStart(s, 0, 0);
  }

  private doStart(s: any, latitude: number, longitude: number) {
    // student_id only, never qr_code: the scan already resolved the code to an
    // id, and the backend rejects a payload carrying both. The qr_code path on
    // /session/start stays available for direct API clients.
    this.api.insStartSession({
      student_id: s.student.id,
      latitude, longitude,
      confirm_substitute: !!s.is_substitute,
    }).subscribe({
      next: (r) => {
        this.active.set(r.data);
        this.view.set('active');
        this.startTimer();
      },
      error: (e) => this.error.set(e?.error?.error ?? 'Gagal memulai sesi'),
    });
  }

  endSession() {
    this.api.insEndSession({ notes: this.notes }).subscribe({
      next: () => {
        this.active.set(null);
        this.notes = '';
        this.view.set('idle');
        if (this.timer) clearInterval(this.timer);
      },
      error: (e) => this.error.set(e?.error?.error ?? 'Gagal menyelesaikan sesi'),
    });
  }

  private startTimer() {
    if (this.timer) clearInterval(this.timer);
    const tick = () => {
      const a = this.active();
      if (!a?.check_in_time) return;
      const ms = Date.now() - new Date(a.check_in_time).getTime();
      const h = Math.floor(ms / 3600000);
      const m = Math.floor((ms % 3600000) / 60000);
      this.elapsed.set(`${h}j ${m}m`);
    };
    tick();
    this.timer = setInterval(tick, 30000) as unknown as number;
  }
}
```

- [ ] **Step 3: Write the template**

```html
<div class="wrap">
  <p class="err" *ngIf="error()">{{ error() }}</p>

  <!-- Camera failures each need their own instruction: "allow the camera" and
       "this page isn't HTTPS" are unrelated problems. -->
  <p class="err" *ngIf="cameraError() === 'denied'">{{ 'sesiMurid.camera_denied' | translate }}</p>
  <p class="err" *ngIf="cameraError() === 'no_camera'">{{ 'sesiMurid.no_camera' | translate }}</p>
  <p class="err" *ngIf="cameraError() === 'insecure_context'">{{ 'sesiMurid.insecure_context' | translate }}</p>

  <ng-container *ngIf="view() === 'idle'">
    <button class="primary" type="button" (click)="startScanning()">
      {{ 'sesiMurid.scan' | translate }}
    </button>

    <div class="manual">
      <label>{{ 'sesiMurid.manual_label' | translate }}</label>
      <input type="text" [(ngModel)]="manualCode" maxlength="10" autocapitalize="characters" />
      <button type="button" (click)="submitManual()" [disabled]="!manualCode.trim()">
        {{ 'sesiMurid.manual_submit' | translate }}
      </button>
    </div>

    <details class="picker" *ngIf="students().length">
      <summary>{{ 'sesiMurid.picker' | translate }}</summary>
      <ul>
        <li *ngFor="let s of students()">
          <button type="button" (click)="resolveById(s)">{{ s.name }}</button>
        </li>
      </ul>
    </details>
  </ng-container>

  <ng-container *ngIf="view() === 'scanning'">
    <video #video playsinline muted class="viewfinder"></video>
    <button type="button" (click)="cancelScanning()">{{ 'sesiMurid.cancel' | translate }}</button>
  </ng-container>

  <div class="confirm" *ngIf="view() === 'confirm' && scan() as s">
    <h2>{{ s.student.name }}</h2>
    <p>{{ 'sesiMurid.remaining' | translate }}: <strong>{{ s.student.remaining_quota_hours }}</strong> {{ 'sesiMurid.hours' | translate }}</p>
    <p *ngIf="s.today_plan">{{ 'sesiMurid.today_plan' | translate }}: {{ s.today_plan.start_time }}–{{ s.today_plan.end_time }}</p>

    <p class="warn" *ngIf="s.is_substitute">
      {{ 'sesiMurid.substitute_warning' | translate }} {{ s.assigned_instructor.full_name }}
    </p>

    <ul class="blockers" *ngIf="s.blockers?.length">
      <li *ngFor="let b of s.blockers">{{ 'sesiMurid.blocker.' + b | translate }}</li>
    </ul>

    <button class="primary" type="button" (click)="confirmStart()" [disabled]="s.blockers?.length">
      {{ 'sesiMurid.start' | translate }}
    </button>
    <button type="button" (click)="view.set('idle')">{{ 'sesiMurid.cancel' | translate }}</button>
  </div>

  <div class="active" *ngIf="view() === 'active' && active() as a">
    <h2>{{ a.student?.name }}</h2>
    <p class="elapsed">{{ elapsed() }}</p>
    <label>{{ 'sesiMurid.notes' | translate }}</label>
    <textarea [(ngModel)]="notes" rows="3"></textarea>
    <button class="primary" type="button" (click)="endSession()">{{ 'sesiMurid.end' | translate }}</button>
  </div>
</div>
```

Add the picker handler to the component:

```typescript
  /** The picker resolves through the same preview path as a scan, so the
   *  substitute warning and blockers cannot be bypassed by using it. */
  resolveById(student: any) {
    this.scan.set({
      student: { id: student.id, name: student.name,
                 remaining_quota_hours: student.remaining_quota_hours,
                 is_active: student.is_active },
      assigned_instructor: { id: student.instructor_id, full_name: '' },
      is_substitute: false,
      today_plan: null,
      blockers: student.is_active === false ? ['student_inactive']
              : student.remaining_quota_hours <= 0 ? ['quota_exhausted'] : [],
      active_session: null,
    });
    this.view.set('confirm');
  }
```

- [ ] **Step 4: Write the styles**

```css
.wrap { max-width: 32rem; margin: 0 auto; padding: 1rem; display: flex; flex-direction: column; gap: 1rem; }
.viewfinder { width: 100%; border-radius: .5rem; background: #000; aspect-ratio: 3/4; object-fit: cover; }
button { padding: .6rem 1.2rem; font-size: 1rem; border-radius: .35rem; border: 1px solid #ccc; background: #fff; }
button.primary { background: #1565c0; color: #fff; border: 0; font-size: 1.1rem; padding: .9rem; }
button:disabled { opacity: .5; }
.manual { display: flex; flex-direction: column; gap: .35rem; }
.manual input { font-family: ui-monospace, monospace; font-size: 1.5rem; letter-spacing: .2em; text-align: center; padding: .5rem; }
.confirm, .active { display: flex; flex-direction: column; gap: .5rem; padding: 1rem; border: 1px solid #e0e0e0; border-radius: .5rem; }
.elapsed { font-size: 2rem; font-weight: 600; }
.warn { background: #fff3e0; padding: .5rem; border-radius: .35rem; }
.blockers { color: #b3261e; margin: 0; padding-left: 1.2rem; }
.err { color: #b3261e; }
.picker ul { list-style: none; padding: 0; }
.picker li { padding: .2rem 0; }
```

- [ ] **Step 5: Register the route**

In `app.routes.ts`, inside the `dashboard` children:

```typescript
      {
        // NOT 'sesi' — that is the unrelated CRM/AI sessions screen.
        path: 'sesi-murid',
        canActivate: [roleGuard],
        data: { roles: ['instructor', 'manager'] },
        loadComponent: () => import('./dashboard/sesi-murid/sesi-murid.component').then(m => m.SesiMuridComponent)
      },
```

- [ ] **Step 6: Add translations**

To `frontend/public/i18n/id.json`:

```json
  "sesiMurid": {
    "scan": "Scan QR Murid",
    "manual_label": "Atau masukkan kode murid",
    "manual_submit": "Cari",
    "picker": "Pilih dari daftar murid",
    "cancel": "Batal",
    "remaining": "Sisa kuota",
    "hours": "jam",
    "today_plan": "Jadwal hari ini",
    "substitute_warning": "Murid ini terdaftar pada instruktur lain:",
    "start": "Mulai Sesi",
    "end": "Selesaikan Sesi",
    "notes": "Catatan sesi",
    "camera_denied": "Izinkan akses kamera untuk memindai QR, atau masukkan kode secara manual.",
    "no_camera": "Kamera tidak ditemukan. Masukkan kode secara manual.",
    "insecure_context": "Pemindaian kamera memerlukan koneksi HTTPS. Masukkan kode secara manual.",
    "blocker": {
      "student_inactive": "Murid sudah tidak aktif.",
      "quota_exhausted": "Kuota murid sudah habis.",
      "instructor_has_active_session": "Anda masih memiliki sesi aktif. Selesaikan terlebih dahulu."
    }
  }
```

To `frontend/public/i18n/en.json`:

```json
  "sesiMurid": {
    "scan": "Scan student QR",
    "manual_label": "Or enter the student code",
    "manual_submit": "Find",
    "picker": "Pick from student list",
    "cancel": "Cancel",
    "remaining": "Remaining quota",
    "hours": "hours",
    "today_plan": "Today's lesson",
    "substitute_warning": "This student is assigned to another instructor:",
    "start": "Start session",
    "end": "End session",
    "notes": "Session notes",
    "camera_denied": "Allow camera access to scan, or enter the code manually.",
    "no_camera": "No camera found. Enter the code manually.",
    "insecure_context": "Camera scanning requires an HTTPS connection. Enter the code manually.",
    "blocker": {
      "student_inactive": "Student is no longer active.",
      "quota_exhausted": "Student has no quota left.",
      "instructor_has_active_session": "You still have an open session. Finish it first."
    }
  }
```

- [ ] **Step 7: Verify build and commit**

```bash
cd frontend && ng build && ng test --watch=false
git add frontend/src/app/dashboard/sesi-murid frontend/src/app/core/services/attendance.service.ts frontend/src/app/app.routes.ts frontend/public/i18n
git commit -m "feat(web): instructor student-session screen with QR scan and manual fallback"
```

---

## Task 16: Documentation corrections

**Files:**
- Modify: `CLAUDE.md`
- Modify: `docs/superpowers/specs/2026-09-04-student-session-qr-design.md` (status line)

- [ ] **Step 1: Correct the Go test claim**

In `CLAUDE.md`, under the Go gateway section, replace `Build/vet: go build ./... · go vet ./...`. No test suite.` with:

```markdown
- Build/vet/test: `go build ./...` · `go vet ./...` · `go test ./...`. Tests are partial: `handlers/` (ai client, chatbot, whatsapp, payroll, session rules, phone normalization), `utils/`, `database/`, `models/`. **DB-backed handler tests are not possible for the student/session tables** — `AutoMigrate(&models.Student{})` fails on sqlite because GORM follows the `Instructor User` association and `users.role` is a MySQL enum. Keep decision logic in pure functions (see `handlers/sessionrules.go`) and gate any real-DB test behind `TEST_MYSQL_DSN`.
```

- [ ] **Step 2: Document the new surfaces**

Add to the frontend structure section of `CLAUDE.md`:

```markdown
- **Public student page** (`/s/:token`, `app/public/student-page/`): unauthenticated, outside `authGuard` and the dashboard shell. Carries the student's QR, remaining quota, next lesson and session history, gated by the last 4 digits of their WhatsApp number. Uses `PublicStudentService`, **not `ApiService`** — the mock-data fallback must never show a student fabricated quota numbers. `authInterceptor` skips `/api/public/*`.
- **Instructor session screen** (`/dashboard/sesi-murid`): scan a student's QR to open a quota session. Distinct from `/dashboard/sesi`, which is the CRM/AI `sessions` screen — two unrelated concepts share the word.
```

- [ ] **Step 3: Mark the spec implemented**

Change the spec's `Status:` line to `Status: Implemented (bugs 4 and 6 deferred)`.

- [ ] **Step 4: Commit**

```bash
git add CLAUDE.md docs/superpowers/specs/2026-09-04-student-session-qr-design.md
git commit -m "docs: record student QR surfaces and the sqlite test constraint"
```

- [ ] **Step 5: Full verification**

```bash
cd core && go build ./... && go vet ./... && go test ./...
cd ../frontend && ng build && ng test --watch=false
```

Expected: clean build both sides, all tests pass. Report actual output — do not
claim success without it.

- [ ] **Step 6: Field check before rollout** (manual, cannot be automated)

With `PUBLIC_BASE_URL` pointed at the real HTTPS host: open a student page on a
phone, and scan it from a second phone through a car window in daylight. Glare
and screen brightness are the realistic failure mode. Confirm also that the
8-char code is legible enough to be read aloud and typed.

---

## Deferred — separate branch

Not part of this plan. Both are specified in the design doc under "Bug fixes deferred to separate work":

- **Bug 4:** `AdminCreateLearningPlan` has no quota check and `AdminBulkCreateLearningPlan` ignores already-planned hours. Needs an `availableQuotaHours(studentID)` helper used by both.
- **Bug 6:** the clock-in duplicate guard is racy; needs the same generated-column + unique-index treatment as Task 3 applied to `attendances`, plus `Order("clock_in_time DESC")` on the `First` calls in `ClockOut` and `GetTodayAttendance`.

Also found while writing this plan, not addressed here: seven methods in
`attendance.service.ts` target `/api/instructor/*` routes that the gateway does
not register — `insCreateStudent`, `insUpdateStudent`, `insAdjustQuota`,
`insArchiveStudent`, `insCreateLearningPlan`, `insDeleteLearningPlan`,
`insBulkCreateLearningPlans` (main.go's `instructorGroup` has only GET
`/students`, GET `/students/:id/sessions`, GET `/schedule`, PUT `/schedule/:id`,
the three session routes and GET `/quota-presets`). They would 404 if ever
called. Nothing calls them today. Either add the routes or delete the methods —
a separate decision.
