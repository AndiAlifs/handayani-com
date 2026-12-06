package handlers

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/models"
	"handayani-core/whatsapp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const msgHMACKey = "msg-webhook-key"

// msgSetHMAC configures the webhook signing key for the test.
func msgSetHMAC(t *testing.T, key string) {
	t.Helper()
	msgKeepWAState(t)
	waMu.Lock()
	waCfg.HMACKey = key
	waMu.Unlock()
}

func msgSign(body []byte) string {
	mac := hmac.New(sha512.New, []byte(msgHMACKey))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// msgPostWebhook delivers body to the webhook with the given signature.
func msgPostWebhook(t *testing.T, body io.Reader, sig string) *httptest.ResponseRecorder {
	t.Helper()
	r := gin.New()
	r.POST("/wh", WAWebhook)
	req := httptest.NewRequest(http.MethodPost, "/wh", body)
	if sig != "" {
		req.Header.Set("X-Webhook-Hmac", sig)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// msgDeliver signs and delivers one WAHA event.
func msgDeliver(t *testing.T, event, session string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	p, _ := json.Marshal(payload)
	raw, _ := json.Marshal(map[string]any{"event": event, "session": session, "payload": json.RawMessage(p)})
	w := msgPostWebhook(t, strings.NewReader(string(raw)), msgSign(raw))
	if w.Code != http.StatusOK || decodeJSON(t, w)["ok"] != true {
		t.Fatalf("%s delivery: %d %s", event, w.Code, w.Body.String())
	}
	return w
}

// msgWebhookDB is a test database with the webhook key configured and
// auto-reply off.
func msgWebhookDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := msgDB(t)
	msgOpenPolicy(t, db)
	msgSetHMAC(t, msgHMACKey)
	return db
}

type msgErrReader struct{}

func (msgErrReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestMsgWebhookRejectsUnreadableBody(t *testing.T) {
	msgWebhookDB(t)
	if w := msgPostWebhook(t, msgErrReader{}, "x"); w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", w.Code)
	}
}

// Fail closed: without a key the webhook accepts nothing, even a request that
// would otherwise be valid.
func TestMsgWebhookRefusesWithoutKey(t *testing.T) {
	db := msgDB(t)
	msgSetHMAC(t, "")
	raw := []byte(`{"event":"session.status","session":"default","payload":{"status":"WORKING"}}`)

	w := msgPostWebhook(t, strings.NewReader(string(raw)), msgSign(raw))
	if w.Code != http.StatusServiceUnavailable || decodeJSON(t, w)["error"] != "webhook not configured" {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	var n int64
	db.Model(&models.WhatsAppSession{}).Count(&n)
	if n != 0 {
		t.Fatal("an unauthenticated webhook mutated the database")
	}
}

func TestMsgWebhookRejectsBadSignature(t *testing.T) {
	db := msgWebhookDB(t)
	raw := `{"event":"session.status","session":"default","payload":{"status":"WORKING"}}`

	for _, sig := range []string{"", "deadbeef", msgSign([]byte(raw + " "))} {
		w := msgPostWebhook(t, strings.NewReader(raw), sig)
		if w.Code != http.StatusUnauthorized || decodeJSON(t, w)["error"] != "bad hmac" {
			t.Fatalf("sig %q: got %d %s", sig, w.Code, w.Body.String())
		}
	}
	var n int64
	db.Model(&models.WhatsAppSession{}).Count(&n)
	if n != 0 {
		t.Fatal("a forged webhook mutated the database")
	}
}

func TestMsgWebhookRejectsMalformedJSON(t *testing.T) {
	msgWebhookDB(t)
	raw := []byte(`{"event":`)
	if w := msgPostWebhook(t, strings.NewReader(string(raw)), msgSign(raw)); w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", w.Code)
	}
}

// WAHA's status reports upsert the session row and move the dashboard badge.
func TestMsgWebhookSessionStatus(t *testing.T) {
	db := msgWebhookDB(t)
	events := msgSubscribe(t)

	msgDeliver(t, "session.status", "default", map[string]string{"status": "SCAN_QR_CODE"})
	if ev := msgNextEvent(t, events, "status"); ev["status"] != "SCAN_QR_CODE" || ev["sessionName"] != "default" {
		t.Fatalf("pushed = %v", ev)
	}
	msgDeliver(t, "session.status", "default", map[string]string{"status": "WORKING"})
	msgNextEvent(t, events, "status")

	var rows []models.WhatsAppSession
	db.Find(&rows)
	if len(rows) != 1 || rows[0].Status != "WORKING" {
		t.Fatalf("rows = %+v", rows)
	}

	// A report missing its session or status changes nothing.
	msgDeliver(t, "session.status", "", map[string]string{"status": "FAILED"})
	msgDeliver(t, "session.status", "default", map[string]string{})
	db.Find(&rows)
	if len(rows) != 1 || rows[0].Status != "WORKING" {
		t.Fatalf("incomplete reports changed rows: %+v", rows)
	}
	msgNoEvent(t, events)
}

// Delivery acks move an outbound row's status and push the whole row.
func TestMsgWebhookAckUpdatesMessageStatus(t *testing.T) {
	db := msgWebhookDB(t)
	row := models.WhatsAppMessageLog{Direction: "outbound", ChatID: "628@c.us", Content: "hi",
		Status: "sent", WahaMessageID: msgStr("W1")}
	db.Create(&row)
	events := msgSubscribe(t)

	msgDeliver(t, "message.ack", "default", map[string]any{"id": "W1", "ack": 3})
	var got models.WhatsAppMessageLog
	db.First(&got, row.ID)
	if got.Status != "read" {
		t.Fatalf("status = %q, want read", got.Status)
	}
	if ev := msgNextEvent(t, events, "message"); ev["status"] != "read" || ev["content"] != "hi" {
		t.Fatalf("pushed = %v", ev)
	}

	// An unknown ack code, an ack without an id and an ack for a message we
	// never sent all leave the log alone and push nothing.
	msgDeliver(t, "message.ack", "default", map[string]any{"id": "W1", "ack": 99})
	msgDeliver(t, "message.ack", "default", map[string]any{"ack": 2})
	msgDeliver(t, "message.ack", "default", map[string]any{"id": "NOPE", "ack": 2})
	db.First(&got, row.ID)
	if got.Status != "read" {
		t.Fatalf("status = %q after ignorable acks", got.Status)
	}
	msgNoEvent(t, events)
}

// Acks arrive late and out of order. One that would move a message backwards
// is ignored: ack 0 after "sent" used to set "pending", which the send-rate
// windows do not count.
func TestMsgWebhookAckNeverMovesBackwards(t *testing.T) {
	db := msgWebhookDB(t)
	row := models.WhatsAppMessageLog{Direction: "outbound", ChatID: "628@c.us", Content: "hi",
		Status: "sent", WahaMessageID: msgStr("W2")}
	db.Create(&row)
	status := func() string {
		var got models.WhatsAppMessageLog
		db.First(&got, row.ID)
		return got.Status
	}
	steps := []struct {
		ack  int
		want string
	}{
		{0, "sent"},       // pending after sent: ignored
		{3, "read"},       // forward
		{2, "read"},       // delivered after read: ignored
		{-1, "read"},      // a failure after it was read: ignored
	}
	for _, s := range steps {
		msgDeliver(t, "message.ack", "default", map[string]any{"id": "W2", "ack": s.ack})
		if got := status(); got != s.want {
			t.Fatalf("after ack %d: status %q, want %q", s.ack, got, s.want)
		}
	}
	// A failure is replaced by a later delivery, which proves it arrived.
	db.Model(&row).Update("status", "failed")
	msgDeliver(t, "message.ack", "default", map[string]any{"id": "W2", "ack": 2})
	if got := status(); got != "delivered" {
		t.Fatalf("delivered after failed: %q", got)
	}
}

// An inbound message is logged once, attributed to its sender, and our own
// echoes are ignored.
func TestMsgWebhookLogsInboundOnce(t *testing.T) {
	db := msgWebhookDB(t)
	ins := seedInstructor(t, db, "ins")
	student := seedStudent(t, db, "Sari", ins.ID, 10)
	from := student.WhatsApp + "@c.us"
	events := msgSubscribe(t)

	msgDeliver(t, "message", "default", map[string]any{"id": "IN1", "from": "62899@c.us", "fromMe": true, "body": "echo"})
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("our own message was logged: %+v", rows)
	}

	msgDeliver(t, "message", "default", map[string]any{"id": "IN1", "from": from, "body": "jam berapa?"})
	rows := msgLogs(t, db)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	got := rows[0]
	if got.Direction != "inbound" || got.Content != "jam berapa?" || got.Status != "delivered" ||
		got.PhoneNumber != student.WhatsApp || got.ContactType != ContactStudent || got.ContactName != "Sari" ||
		got.WahaMessageID == nil || *got.WahaMessageID != "IN1" {
		t.Fatalf("logged = %+v", got)
	}
	if ev := msgNextEvent(t, events, "message"); ev["direction"] != "inbound" {
		t.Fatalf("pushed = %v", ev)
	}

	// WAHA redelivers a webhook it did not get a 200 for: the unique id makes
	// the second delivery a no-op.
	msgDeliver(t, "message", "default", map[string]any{"id": "IN1", "from": from, "body": "jam berapa?"})
	if rows := msgLogs(t, db); len(rows) != 1 {
		t.Fatalf("redelivery logged again: %d rows", len(rows))
	}
	msgNoEvent(t, events)
}

// msgWaitOutbound waits until the goroutine the webhook started has queued
// and published its outbound row (its last step), then returns the rows.
func msgWaitOutbound(t *testing.T, db *gorm.DB, events chan waEvent) []models.WhatsAppMessageLog {
	t.Helper()
	for {
		if ev := msgNextEvent(t, events, "message"); ev["direction"] == "outbound" {
			break
		}
	}
	var rows []models.WhatsAppMessageLog
	db.Where("direction = ?", "outbound").Order("id asc").Find(&rows)
	if len(rows) != 1 {
		t.Fatalf("outbound rows = %d, want 1", len(rows))
	}
	return rows
}

// STOP unsubscribes the sender before anything else reads the message, and
// is confirmed with the fixed acknowledgement — never with a chatbot answer.
func TestMsgWebhookStopKeywordOptsOut(t *testing.T) {
	db := msgWebhookDB(t)
	db.Create(&models.AIConfig{ID: models.AIConfigRowID, ChatEnabled: true})
	dispatched := make(chan whatsapp.MessagePayload, 1)
	prev := chatbotDispatch
	chatbotDispatch = func(_ context.Context, p whatsapp.MessagePayload) { dispatched <- p }
	t.Cleanup(func() { chatbotDispatch = prev })

	events := msgSubscribe(t)
	msgDeliver(t, "message", "default", map[string]any{"id": "S1", "from": "6281200001@c.us", "body": " Stop! "})

	rows := msgWaitOutbound(t, db, events)
	if rows[0].Content != optOutAckText || rows[0].Context != ContextChatbot || rows[0].ChatID != "6281200001@c.us" {
		t.Fatalf("ack = %+v", rows[0])
	}
	var opt models.WhatsAppOptOut
	if err := db.First(&opt).Error; err != nil {
		t.Fatalf("no opt-out recorded: %v", err)
	}
	if opt.PhoneNumber != "6281200001" || opt.Source != "keyword" || opt.Note != "Stop!" {
		t.Fatalf("opt-out = %+v", opt)
	}
	select {
	case p := <-dispatched:
		t.Fatalf("STOP was handed to the chatbot: %+v", p)
	default:
	}
}

// The acknowledgement still goes out when the opt-out cannot be stored, so
// the sender is not left wondering; the failure is logged.
func TestMsgWebhookStopStillAcksWhenOptOutFails(t *testing.T) {
	db := msgWebhookDB(t)
	msgFailWrites(t, db, "whats_app_opt_outs")

	events := msgSubscribe(t)
	msgDeliver(t, "message", "default", map[string]any{"id": "S2", "from": "6281200002@c.us", "body": "berhenti"})

	rows := msgWaitOutbound(t, db, events)
	if rows[0].Content != optOutAckText {
		t.Fatalf("ack = %q", rows[0].Content)
	}
	var n int64
	db.Model(&models.WhatsAppOptOut{}).Count(&n)
	if n != 0 {
		t.Fatalf("opt-outs = %d despite the failing table", n)
	}
}

// Opting back in clears the opt-out and confirms it.
func TestMsgWebhookOptInKeywordClearsOptOut(t *testing.T) {
	db := msgWebhookDB(t)
	if _, err := recordOptOut("6281200003", "keyword", "STOP"); err != nil {
		t.Fatal(err)
	}

	events := msgSubscribe(t)
	msgDeliver(t, "message", "default", map[string]any{"id": "M1", "from": "6281200003@c.us", "body": "MULAI"})

	rows := msgWaitOutbound(t, db, events)
	if rows[0].Content != optInAckText {
		t.Fatalf("ack = %q", rows[0].Content)
	}
	if out, _ := readOptOut("6281200003@c.us"); out {
		t.Fatal("still opted out after MULAI")
	}
}

// With the assistant on, an ordinary message is handed to the chatbot; with
// it off, nothing answers.
func TestMsgWebhookDispatchesToChatbotOnlyWhenEnabled(t *testing.T) {
	db := msgWebhookDB(t)
	dispatched := make(chan whatsapp.MessagePayload, 2)
	prev := chatbotDispatch
	chatbotDispatch = func(_ context.Context, p whatsapp.MessagePayload) { dispatched <- p }
	t.Cleanup(func() { chatbotDispatch = prev })

	msgDeliver(t, "message", "default", map[string]any{"id": "Q0", "from": "6281200004@c.us", "body": "harga?"})
	if rows := msgLogs(t, db); len(rows) != 1 || rows[0].Direction != "inbound" {
		t.Fatalf("assistant off: rows = %+v", rows)
	}

	db.Create(&models.AIConfig{ID: models.AIConfigRowID, ChatEnabled: true})
	msgDeliver(t, "message", "default", map[string]any{"id": "Q1", "from": "6281200004@c.us", "body": "harga SIM A?"})
	select {
	case p := <-dispatched:
		if p.ID != "Q1" || p.Body != "harga SIM A?" || p.From != "6281200004@c.us" {
			t.Fatalf("dispatched = %+v", p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the message was never handed to the chatbot")
	}
	select {
	case extra := <-dispatched:
		t.Fatalf("dispatched while the assistant was off: %+v", extra)
	default:
	}
}

func TestMsgWebhookIgnoresUnknownEvents(t *testing.T) {
	db := msgWebhookDB(t)
	msgDeliver(t, "presence.update", "default", map[string]string{"id": "x"})
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("unknown event wrote %d row(s)", len(rows))
	}
}
