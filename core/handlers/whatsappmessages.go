package handlers

// The WhatsApp message log: a filtered, cursor-paginated read plus the pure
// helpers that shape the query. Filtering is server-side because the endpoint is
// capped — filtering in the browser would only ever search the rows already
// fetched, which silently hides older matches.

import (
	"net/http"
	"strconv"
	"strings"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

const (
	messagePageDefault = 50
	messagePageMax     = 200
)

// messageFilter is the parsed, normalized form of the query string.
type messageFilter struct {
	Phone string // digits only, ready for a LIKE match on phone_number
	// Contact is the SAME box as Phone but unnormalised, for matching
	// contact_name. Phone is stripped to digits, so a name typed there becomes
	// "" — matching on Phone alone made a name search filter nothing at all.
	Contact   string
	Direction string // inbound|outbound, or "" for both
	Status    string // queued|pending|sent|delivered|read|failed|blocked, or ""
	Context   string // manual|chatbot|reminder|..., or ""
	// ContactType is student|instructor|manager|employee|lead|unknown, or ""
	// for any — answers "show me only what went to instructors".
	ContactType string
	Query       string // free text over the message body
	Limit       int
	Before      uint // cursor: return rows with a lower id than this
}

// messageContextLimit mirrors the size:32 on WhatsAppMessageLog.Context, so a
// filter value that could not have been stored is never sent to the database.
const messageContextLimit = 32

var (
	messageDirections = map[string]bool{"inbound": true, "outbound": true}
	// "queued" and "blocked" are the queue's own states: waiting for the rate
	// policy, and suppressed because the recipient opted out. Both must be
	// filterable — a message that has not gone out yet is exactly what a
	// manager comes to this screen to find.
	messageStatuses = map[string]bool{
		"queued": true, "pending": true, "sent": true, "delivered": true,
		"read": true, "failed": true, "blocked": true,
	}
)

// normalizePhoneQuery prepares a phone fragment for a LIKE match. A leading zero
// becomes 62 so typing "0853..." finds a row stored as "6285...", but a bare
// fragment is left alone so searching the middle of a number still works.
func normalizePhoneQuery(s string) string {
	var digits strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if strings.HasPrefix(d, "0") {
		return "62" + d[1:]
	}
	return d
}

// parseMessageFilter normalizes and clamps the query string. Pure, so the
// normalization rules are testable without a database or a live request.
func parseMessageFilter(get func(string) string) messageFilter {
	f := messageFilter{
		Phone:   normalizePhoneQuery(get("phone")),
		Contact: strings.TrimSpace(get("phone")),
		Query:   strings.TrimSpace(get("q")),
		Limit:   messagePageDefault,
	}
	// An unknown direction or status would silently return nothing, so only
	// known values are honoured; anything else is treated as "no filter".
	if d := strings.ToLower(strings.TrimSpace(get("direction"))); messageDirections[d] {
		f.Direction = d
	}
	if s := strings.ToLower(strings.TrimSpace(get("status"))); messageStatuses[s] {
		f.Status = s
	}
	// Context is not whitelisted — the set grows as notification types ship —
	// but it is length-capped to match the column.
	if ctx := strings.TrimSpace(get("context")); len(ctx) > 0 && len(ctx) <= messageContextLimit {
		f.Context = ctx
	}
	// Same reasoning as context: the set grows with roles, so cap the length
	// rather than whitelisting and silently dropping a new type.
	if ct := strings.ToLower(strings.TrimSpace(get("contactType"))); len(ct) > 0 && len(ct) <= 12 {
		f.ContactType = ct
	}
	if n, err := strconv.Atoi(get("limit")); err == nil && n > 0 {
		f.Limit = n
	}
	if f.Limit > messagePageMax {
		f.Limit = messagePageMax
	}
	if n, err := strconv.ParseUint(get("before"), 10, 64); err == nil && n > 0 {
		f.Before = uint(n)
	}
	return f
}

func GetMessageLog(c *gin.Context) {
	f := parseMessageFilter(c.Query)

	q := database.DB.Model(&models.WhatsAppMessageLog{})
	// One box, two columns: the digits form matches phone_number, the raw form
	// matches contact_name, so "Aulia" and "62812…" both work. Built from
	// whichever forms survive, because a name normalises to no digits at all.
	// Text columns compare under LOWER: Postgres's LIKE is case-sensitive
	// (MySQL's collation was not), and sqlite, the test database, has no ILIKE.
	switch {
	case f.Phone != "" && f.Contact != "":
		q = q.Where("phone_number LIKE ? OR LOWER(contact_name) LIKE LOWER(?)", "%"+f.Phone+"%", "%"+f.Contact+"%")
	case f.Phone != "":
		q = q.Where("phone_number LIKE ?", "%"+f.Phone+"%")
	case f.Contact != "":
		q = q.Where("LOWER(contact_name) LIKE LOWER(?)", "%"+f.Contact+"%")
	}
	if f.ContactType != "" {
		q = q.Where("contact_type = ?", f.ContactType)
	}
	if f.Direction != "" {
		q = q.Where("direction = ?", f.Direction)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Context != "" {
		q = q.Where("context = ?", f.Context)
	}
	if f.Query != "" {
		q = q.Where("LOWER(content) LIKE LOWER(?)", "%"+f.Query+"%")
	}
	if f.Before > 0 {
		q = q.Where("id < ?", f.Before)
	}

	logs := make([]models.WhatsAppMessageLog, 0)
	q.Order("id desc").Limit(f.Limit).Find(&logs)
	c.JSON(http.StatusOK, logs)
}
