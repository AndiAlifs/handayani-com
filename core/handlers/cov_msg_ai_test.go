package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/whatsapp"

	"github.com/gin-gonic/gin"
)

// msgRouter mounts h on route for every method, as main.go mounts the proxy.
func msgRouter(h gin.HandlerFunc, route string) *gin.Engine {
	r := gin.New()
	r.Any(route, h)
	return r
}

// msgFakeAI stands in for the FastAPI service and records the chat messages
// it is asked.
type msgFakeAI struct {
	mu   sync.Mutex
	asks []string
}

func (f *msgFakeAI) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asks...)
}

// msgStartAI points AI_SERVICE_URL at a fake answering with h.
func msgStartAI(t *testing.T, h http.HandlerFunc) *msgFakeAI {
	t.Helper()
	f := &msgFakeAI{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.asks = append(f.asks, req.Message)
		f.mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("AI_SERVICE_URL", srv.URL)
	return f
}

func TestMsgCallChatbotAIErrors(t *testing.T) {
	t.Setenv("AI_SERVICE_URL", "http://bad\x7fhost")
	if _, err := callChatbotAI(context.Background(), "halo", ""); err == nil {
		t.Fatal("a malformed service URL must error")
	}

	msgStartAI(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{not json") })
	if out, err := callChatbotAI(context.Background(), "halo", ""); err == nil || out != nil {
		t.Fatalf("an undecodable reply must error, got %+v %v", out, err)
	}
}

// ==================== CHATBOT ====================

func TestMsgDispatchChatbotCallsSeamAndSurvivesPanic(t *testing.T) {
	prev := chatbotDispatch
	t.Cleanup(func() { chatbotDispatch = prev })

	var got whatsapp.MessagePayload
	chatbotDispatch = func(_ context.Context, p whatsapp.MessagePayload) { got = p }
	dispatchChatbot(context.Background(), whatsapp.MessagePayload{From: "628@c.us", Body: "halo"})
	if got.From != "628@c.us" || got.Body != "halo" {
		t.Fatalf("dispatched = %+v", got)
	}

	chatbotDispatch = func(context.Context, whatsapp.MessagePayload) { panic("malformed model reply") }
	dispatchChatbot(context.Background(), whatsapp.MessagePayload{From: "628@c.us"}) // must not propagate
}

func TestMsgSendKeywordAck(t *testing.T) {
	db := msgDB(t)
	sendKeywordAck(context.Background(), "628123@c.us", optInAckText)
	rows := msgLogs(t, db)
	if len(rows) != 1 || rows[0].Content != optInAckText || rows[0].Context != ContextChatbot || rows[0].Status != statusQueued {
		t.Fatalf("rows = %+v", rows)
	}

	// A failed write is logged, not panicked over.
	msgFailOn(t, db, "create", "whats_app_message_logs")
	sendKeywordAck(context.Background(), "628123@c.us", optOutAckText)
	if rows := msgLogs(t, db); len(rows) != 1 {
		t.Fatalf("rows = %d after a failed write", len(rows))
	}

	// And a panic underneath is recovered: it runs in a goroutine off the
	// webhook, where an unrecovered panic would end the process.
	saved := database.DB
	database.DB = nil
	defer func() { database.DB = saved }()
	sendKeywordAck(context.Background(), "628123@c.us", optOutAckText)
}

// A message with no text gets the text-only notice without asking the model.
func TestMsgReplyToChatbotMessageWithoutText(t *testing.T) {
	db := msgDB(t)
	ai := msgStartAI(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the model was asked about an empty message")
	})
	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "628777@c.us", Body: "   ", HasMedia: true})
	rows := msgLogs(t, db)
	if len(rows) != 1 || rows[0].Content != chatbotTextOnlyNotice || rows[0].ChatID != "628777@c.us" {
		t.Fatalf("rows = %+v", rows)
	}
	if len(ai.asked()) != 0 {
		t.Fatal("the AI service was called")
	}
}

// A blank model answer is replaced by the fallback naming the configured
// office contact.
func TestMsgReplyToChatbotMessageBlankReplyFallsBack(t *testing.T) {
	db := msgDB(t)
	db.Create(&models.AIConfig{ID: models.AIConfigRowID, ContactInfo: "0800-111"})
	ai := msgStartAI(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(chatReply{Reply: "  ", Citations: []string{"x"}})
	})
	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "628777@c.us", Body: "jadwal?"})
	rows := msgLogs(t, db)
	if len(rows) != 1 || !strings.Contains(rows[0].Content, "0800-111") || rows[0].Content != chatbotFallbackText() {
		t.Fatalf("rows = %+v", rows)
	}
	if a := ai.asked(); len(a) != 1 || a[0] != "jadwal?" {
		t.Fatalf("asked = %v", a)
	}
}

// A reply that cannot be queued is dropped quietly (the webhook already
// answered WAHA).
func TestMsgReplyToChatbotMessageQueueFailure(t *testing.T) {
	db := msgDB(t)
	msgStartAI(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(chatReply{Reply: "Rp500.000"})
	})
	msgFailOn(t, db, "create", "whats_app_message_logs")
	replyToChatbotMessage(context.Background(), whatsapp.MessagePayload{From: "628777@c.us", Body: "harga?"})
	if rows := msgLogs(t, db); len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
}

// ==================== AI PROXY ====================

// msgUseProxy swaps the package proxy for one built against the current
// AI_SERVICE_URL, restoring the original afterwards.
func msgUseProxy(t *testing.T) {
	t.Helper()
	prev := aiProxy
	aiProxy = newAIProxy()
	t.Cleanup(func() { aiProxy = prev })
}

// msgGateway serves ProxyToAI on a real server (the proxy needs a real
// ResponseWriter) after pointing the proxy at aiURL, and returns its URL.
func msgGateway(t *testing.T, aiURL, route string) string {
	t.Helper()
	t.Setenv("AI_SERVICE_URL", aiURL)
	msgUseProxy(t) // before the server starts, restored after it stops
	gw := httptest.NewServer(msgRouter(ProxyToAI, route))
	t.Cleanup(gw.Close)
	return gw.URL
}

func TestMsgProxyToAIForwardsRequestUnchanged(t *testing.T) {
	type seen struct{ path, query, auth, body string }
	got := make(chan seen, 1)
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- seen{r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(b)}
		w.Header().Set("Content-Type", "text/markdown")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "# KB")
	}))
	defer ai.Close()
	gw := msgGateway(t, ai.URL, "/api/sessions/:id/analyze")

	req, _ := http.NewRequest(http.MethodPost, gw+"/api/sessions/5/analyze?x=1", strings.NewReader(`{"a":1}`))
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusAccepted || string(body) != "# KB" || resp.Header.Get("Content-Type") != "text/markdown" {
		t.Fatalf("response = %d %q %q", resp.StatusCode, body, resp.Header.Get("Content-Type"))
	}
	if s := <-got; s.path != "/api/sessions/5/analyze" || s.query != "x=1" || s.auth != "Bearer tok" || s.body != `{"a":1}` {
		t.Fatalf("forwarded %+v", s)
	}
}

// A dead AI service is a 502 with a JSON error, never a hung or empty reply.
func TestMsgProxyToAIReturns502WhenServiceDown(t *testing.T) {
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close() // drop the connection without answering
		}
	}))
	defer ai.Close()
	gw := msgGateway(t, ai.URL, "/api/rag/knowledge-sync")

	resp, err := http.Get(gw + "/api/rag/knowledge-sync")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadGateway || string(body) != `{"error":"Layanan AI belum bisa dihubungi. Coba lagi sebentar lagi."}` ||
		resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("got %d %q %q", resp.StatusCode, body, resp.Header.Get("Content-Type"))
	}
}

// An unparseable AI_SERVICE_URL falls back to the default target rather than
// leaving the proxy without one.
func TestMsgNewAIProxyFallsBackOnBadURL(t *testing.T) {
	t.Setenv("AI_SERVICE_URL", "://no-scheme")
	p := newAIProxy()
	r := httptest.NewRequest(http.MethodGet, "/api/rag/knowledge-sync", nil)
	p.Director(r) //nolint:staticcheck // NewSingleHostReverseProxy still routes through Director
	if r.URL.Scheme != "http" || r.URL.Host != "localhost:8081" || r.URL.Path != "/api/rag/knowledge-sync" {
		t.Fatalf("target = %s", r.URL)
	}
}

func TestMsgHealth(t *testing.T) {
	w := callHandler(t, Health, http.MethodGet, "/api/health", "/api/health", "", asUser{})
	if w.Code != http.StatusOK || decodeJSON(t, w)["status"] != "ok" {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

// Ready follows the database: 200 while it answers, 503 once it does not.
func TestMsgReadyFollowsTheDatabase(t *testing.T) {
	db := newTestDB(t)
	w := callHandler(t, Ready, http.MethodGet, "/api/ready", "/api/ready", "", asUser{})
	if w.Code != http.StatusOK || decodeJSON(t, w)["status"] != "ready" {
		t.Fatalf("database up: got %d %s", w.Code, w.Body.String())
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	w = callHandler(t, Ready, http.MethodGet, "/api/ready", "/api/ready", "", asUser{})
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("database closed: got %d %s", w.Code, w.Body.String())
	}
}

// ==================== AI CONFIG ====================

func msgPutAI(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	w := callHandler(t, UpdateAIConfig, http.MethodPut, "/ai", "/ai", body, msgManager)
	return w.Code, decodeJSON(t, w)
}

func TestMsgUpdateAIConfigSavesFields(t *testing.T) {
	db := msgDB(t)
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GEMINI_MODEL", "")

	code, got := msgPutAI(t, `{"model":" gemini-2.5-pro ","contactInfo":" 0800-222 ","persona":"Anda Yani.","apiKey":"k1","chatEnabled":true}`)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, got)
	}
	data := got["data"].(map[string]any)
	if data["model"] != "gemini-2.5-pro" || data["contactInfo"] != "0800-222" || data["persona"] != "Anda Yani." ||
		data["ready"] != true || data["chatEnabled"] != true {
		t.Fatalf("view = %v", data)
	}
	var rec models.AIConfig
	db.First(&rec, models.AIConfigRowID)
	if rec.Model != "gemini-2.5-pro" || rec.ContactInfo != "0800-222" || rec.APIKey != "k1" {
		t.Fatalf("stored = %+v", rec)
	}
	if got := aiContactInfo(); got != "0800-222" {
		t.Fatalf("fallback contact = %q", got)
	}
}

func TestMsgUpdateAIConfigRejects(t *testing.T) {
	db := msgDB(t)
	for body, want := range map[string]string{
		`{"model":`: requestUnreadableText,
		`{"model":"` + strings.Repeat("m", aiModelNameLimit+1) + `"}`: "Nama model terlalu panjang. Periksa lagi nama modelnya.",
	} {
		code, got := msgPutAI(t, body)
		if code != http.StatusBadRequest || got["error"] != want {
			t.Fatalf("%.30s: got %d %v", body, code, got)
		}
	}
	var n int64
	db.Model(&models.AIConfig{}).Count(&n)
	if n != 0 {
		t.Fatal("rejected input was saved")
	}
}

func TestMsgUpdateAIConfigSaveFailure(t *testing.T) {
	db := msgDB(t)
	msgFailWrites(t, db, "ai_configs")
	code, got := msgPutAI(t, `{"persona":"x"}`)
	if code != http.StatusInternalServerError || got["error"] != "Pengaturan asisten belum tersimpan. Coba lagi." {
		t.Fatalf("got %d %v", code, got)
	}
}

// Reset is the only way to clear the key: the row goes and the shipped
// persona is back.
func TestMsgResetAIConfig(t *testing.T) {
	db := msgDB(t)
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GEMINI_MODEL", "")
	db.Create(&models.AIConfig{ID: models.AIConfigRowID, ChatEnabled: true, APIKey: "k", Persona: "lain"})

	w := callHandler(t, ResetAIConfig, http.MethodPost, "/ai/reset", "/ai/reset", "", msgManager)
	data := decodeJSON(t, w)["data"].(map[string]any)
	if w.Code != http.StatusOK || data["persona"] != DefaultAIPersona || data["apiKeySet"] != false || data["chatEnabled"] != false {
		t.Fatalf("got %d %v", w.Code, data)
	}
	var n int64
	db.Model(&models.AIConfig{}).Count(&n)
	if n != 0 {
		t.Fatal("the row survived the reset")
	}

	db.Create(&models.AIConfig{ID: models.AIConfigRowID})
	msgFailOn(t, db, "delete", "ai_configs")
	w = callHandler(t, ResetAIConfig, http.MethodPost, "/ai/reset", "/ai/reset", "", msgManager)
	if w.Code != http.StatusInternalServerError || decodeJSON(t, w)["error"] != "Pengaturan bawaan belum bisa dipulihkan. Coba lagi." {
		t.Fatalf("failing reset: %d %s", w.Code, w.Body.String())
	}
}

func TestMsgTestAIConfig(t *testing.T) {
	msgDB(t)
	ai := msgStartAI(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(chatReply{Reply: "Rp500.000, 10 pertemuan.", Citations: []string{"kursus-3"}})
	})

	// No question: a default one is asked, and a cited answer is grounded.
	w := callHandler(t, TestAIConfig, http.MethodPost, "/ai/test", "/ai/test", "", msgManager)
	data := decodeJSON(t, w)["data"].(map[string]any)
	if w.Code != http.StatusOK || data["reply"] != "Rp500.000, 10 pertemuan." || data["grounded"] != true ||
		data["question"] != "Berapa biaya kursus SIM A dan berapa lama programnya?" {
		t.Fatalf("got %d %v", w.Code, data)
	}
	if a := ai.asked(); len(a) != 1 || a[0] != data["question"] {
		t.Fatalf("asked = %v", a)
	}

	msgStartAI(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(chatReply{Reply: "Maaf."})
	})
	w = callHandler(t, TestAIConfig, http.MethodPost, "/ai/test", "/ai/test", `{"message":"  jadwal?  "}`, msgManager)
	data = decodeJSON(t, w)["data"].(map[string]any)
	if data["question"] != "jadwal?" || data["grounded"] != false {
		t.Fatalf("uncited: %v", data)
	}
}

func TestMsgTestAIConfigServiceDown(t *testing.T) {
	msgDB(t)
	msgStartAI(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	w := callHandler(t, TestAIConfig, http.MethodPost, "/ai/test", "/ai/test", `{"message":"halo"}`, msgManager)
	if w.Code != http.StatusBadGateway ||
		decodeJSON(t, w)["error"] != "Layanan AI belum bisa dihubungi. Coba lagi sebentar lagi. Detail: ai /api/wa/chat: status 503" {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}
