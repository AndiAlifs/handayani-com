# WhatsApp Chatbot (Phase 3 — Grounded Q&A) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn the inbound-only WhatsApp webhook into a reactive assistant that answers each customer DM with a RAG-grounded, Gemini-generated Indonesian reply, deferring to a human phone contact when it can't answer.

**Architecture:** The Go gateway's existing WAHA webhook (`core/handlers/whatsapp_webhook.go`) dispatches each non-self DM to a new orchestrator that calls a new internal FastAPI endpoint `POST /api/wa/chat`. That endpoint reuses the existing RAG knowledge base (`rag._build_kb`) as Gemini grounding and returns a clean reply plus audit citations. The Go orchestrator sends the reply via the existing `waha.Client.SendText` and logs it to `WhatsAppMessageLog`. This mirrors the existing `/analyze` split: AI logic stays in Python, I/O and orchestration stay in Go.

**Tech Stack:** Go (Gin + GORM), Python (FastAPI + PyMySQL + google-genai), MySQL. Tests: Go `httptest` + in-memory SQLite (existing pattern in `core/handlers/whatsapp_test.go`); Python `pytest` + FastAPI `TestClient`.

## Global Constraints

- **Single-turn only.** No conversation memory. The `ChatbotConversation` / `ChatbotMessage` tables stay dormant this phase — do NOT write to them.
- **Reactive-only.** The bot only replies to inbound messages; it never initiates. No proactive sends (lowest WhatsApp ban risk, per spec §18 #2).
- **camelCase JSON on the wire** for all new request/response bodies (matches `core/models/whatsapp.go` and `backend/app/models.py`).
- **Graceful degradation is load-bearing.** Any AI/network failure must degrade to a deterministic defer-to-human reply — never crash, never silence on error.
- **Indonesian copy.** All customer-facing text is Bahasa Indonesia. Official contact numbers: `082191927620` and `082193234971`.
- **Shared `JWT_SECRET`.** The Go gateway and FastAPI service already share it. The webhook has no user token, so the Go orchestrator mints a short-lived internal JWT via `auth.GenerateToken`.
- **No new env vars.** `AI_SERVICE_URL` (default `http://localhost:8081`) and `JWT_SECRET` already exist.
- **Reply text carries no `[#tag]` markers.** Citations are returned as a separate field for audit/logging only — never shown to the customer.

---

## File Structure

**FastAPI (`backend/`)**
- Create `backend/app/wa_ai.py` — `chat_reply(message, kb_markdown) -> ChatReply`: Gemini call + deterministic stub fallback. Mirrors `ai.py`.
- Modify `backend/app/models.py` — add `ChatRequest` and `ChatReply` Pydantic models.
- Create `backend/app/routers/whatsapp_ai.py` — `POST /api/wa/chat` router; reuses `rag._build_kb`.
- Modify `backend/app/main.py` — register the new router.
- Create `backend/tests/test_wa_ai.py` — unit tests for `chat_reply` / `_parse_reply` (no DB).
- Create `backend/tests/test_wa_chat_route.py` — route test via `TestClient` + dependency overrides.

**Go gateway (`core/`)**
- Create `core/handlers/aiclient.go` — `callChatbotAI(message) (*chatReply, error)`: server-side POST to the AI service (not the streaming reverse proxy).
- Create `core/handlers/chatbot.go` — `replyToChatbotMessage(p)` orchestration + the `chatbotDispatch` seam + fallback copy.
- Modify `core/handlers/whatsapp_webhook.go` — dispatch inbound DMs to the orchestrator.
- Create `core/handlers/aiclient_test.go` — `callChatbotAI` against a stub server.
- Create `core/handlers/chatbot_test.go` — orchestration + webhook-dispatch tests.

---

### Task 1: FastAPI chatbot reply logic + models

**Files:**
- Create: `backend/app/wa_ai.py`
- Modify: `backend/app/models.py` (append after `AnalyzeRequest`, end of file)
- Test: `backend/tests/test_wa_ai.py`

**Interfaces:**
- Consumes: nothing (leaf).
- Produces:
  - `ChatRequest(BaseModel)` with `message: str`
  - `ChatReply(BaseModel)` with `reply: str` and `citations: list[str] = []`
  - `chat_reply(message: str, kb_markdown: str) -> ChatReply`
  - `_parse_reply(data: dict) -> ChatReply`
  - `_FALLBACK: ChatReply` (module constant)

- [ ] **Step 1: Write the failing test**

Create `backend/tests/test_wa_ai.py`:

```python
from app.wa_ai import chat_reply, _parse_reply, _FALLBACK


def test_chat_reply_without_api_key_defers(monkeypatch):
    monkeypatch.delenv("GEMINI_API_KEY", raising=False)
    out = chat_reply("Berapa biaya SIM A?", "BASIS PENGETAHUAN: ...")
    assert out.citations == []
    assert "082191927620" in out.reply


def test_chat_reply_blank_message_defers(monkeypatch):
    monkeypatch.setenv("GEMINI_API_KEY", "fake-key")
    out = chat_reply("   ", "KB")
    assert out.reply == _FALLBACK.reply


def test_parse_reply_extracts_reply_and_citations():
    out = _parse_reply({"reply": "Biaya kursus SIM A adalah Rp...", "citations": ["kursus-3"]})
    assert out.reply.startswith("Biaya")
    assert out.citations == ["kursus-3"]


def test_parse_reply_empty_reply_falls_back():
    out = _parse_reply({"reply": "   ", "citations": []})
    assert out.reply == _FALLBACK.reply


def test_parse_reply_coerces_non_list_citations():
    out = _parse_reply({"reply": "Halo", "citations": "kursus-3"})
    assert out.citations == []
```

- [ ] **Step 2: Run test to verify it fails**

Run (from `backend/`): `python -m pytest tests/test_wa_ai.py -v`
Expected: FAIL — `ModuleNotFoundError: No module named 'app.wa_ai'` (collection error). If `pytest` is missing, first run `pip install pytest`.

- [ ] **Step 3: Add the Pydantic models**

Append to `backend/app/models.py`:

```python
class ChatRequest(BaseModel):
    message: str


class ChatReply(BaseModel):
    reply: str
    citations: list[str] = []
```

- [ ] **Step 4: Write the minimal implementation**

Create `backend/app/wa_ai.py`:

```python
"""WhatsApp chatbot reply generation (internal AI service, Phase 3).

Mirrors ai.py: uses Gemini via the google-genai SDK when GEMINI_API_KEY is set;
otherwise falls back to a deterministic defer-to-human reply so the bot stays
safe with zero configuration (graceful degradation, as elsewhere in this app).
The reply text is customer-facing and carries NO source markers; cited source
ids are returned separately for audit only."""
import json
import os

from .models import ChatReply

_CONTACT = "082191927620 atau 082193234971"

_FALLBACK = ChatReply(
    reply=(
        "Maaf, saat ini kami belum dapat menjawab pertanyaan Anda secara otomatis. "
        f"Silakan hubungi tim kami melalui WhatsApp di {_CONTACT}. \U0001f64f"
    ),
    citations=[],
)

_PROMPT = """Anda adalah asisten WhatsApp YPA Handayani yang membantu calon siswa
mendapatkan informasi tentang kursus, harga, instruktur, dan mekanisme pembuatan SIM.

ATURAN:
1. Jawab HANYA berdasarkan Basis Pengetahuan di bawah.
2. Jika informasinya tidak ada di Basis Pengetahuan, JANGAN mengarang — arahkan calon
   siswa ke kontak resmi: {contact}.
3. Jangan menjawab pertanyaan di luar konteks YPA Handayani.
4. Jawab dalam Bahasa Indonesia, sopan dan ringkas (maksimal 3 paragraf).

Kembalikan HANYA JSON valid (tanpa markdown) dengan struktur persis:
{{"reply": "...jawaban untuk pelanggan, TANPA tanda sumber seperti [#kursus-3]...", "citations": ["kursus-3"]}}
"citations" berisi sourceId fakta yang Anda kutip (lihat tanda [#...] pada Basis
Pengetahuan); gunakan [] jika Anda tidak mengutip apa pun.

BASIS PENGETAHUAN:
\"\"\"{kb}\"\"\"

PERTANYAAN PELANGGAN:
\"\"\"{message}\"\"\""""


def _parse_reply(data: dict) -> ChatReply:
    reply = str(data.get("reply", "")).strip()
    if not reply:
        return _FALLBACK
    citations = data.get("citations")
    if not isinstance(citations, list):
        citations = []
    return ChatReply(reply=reply, citations=[str(c) for c in citations])


def chat_reply(message: str, kb_markdown: str) -> ChatReply:
    api_key = os.getenv("GEMINI_API_KEY", "").strip()
    if not api_key or not message.strip():
        return _FALLBACK
    try:
        from google import genai
        from google.genai import types

        client = genai.Client(api_key=api_key)
        prompt = _PROMPT.format(contact=_CONTACT, kb=kb_markdown, message=message)
        resp = client.models.generate_content(
            model=os.getenv("GEMINI_MODEL", "gemini-2.5-flash"),
            contents=prompt,
            config=types.GenerateContentConfig(response_mime_type="application/json"),
        )
        return _parse_reply(json.loads(resp.text))
    except Exception:
        # Any SDK/network/parse failure degrades to the deterministic fallback.
        return _FALLBACK
```

- [ ] **Step 5: Run test to verify it passes**

Run (from `backend/`): `python -m pytest tests/test_wa_ai.py -v`
Expected: PASS (5 passed).

- [ ] **Step 6: Commit**

```bash
git add backend/app/wa_ai.py backend/app/models.py backend/tests/test_wa_ai.py
git commit -m "$(cat <<'EOF'
feat(whatsapp): grounded chatbot reply logic + Pydantic models

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>
EOF
)"
```

---

### Task 2: FastAPI `POST /api/wa/chat` endpoint

**Files:**
- Create: `backend/app/routers/whatsapp_ai.py`
- Modify: `backend/app/main.py:15` (import) and `backend/app/main.py:24` (include_router)
- Test: `backend/tests/test_wa_chat_route.py`

**Interfaces:**
- Consumes: `ChatRequest`, `ChatReply`, `chat_reply` (Task 1); `rag._build_kb(db) -> tuple[str, list]`; `auth.require_auth`; `database.get_db`.
- Produces: FastAPI route `POST /api/wa/chat` accepting `{"message": str}`, returning `{"reply": str, "citations": [str]}`. Module-level names `_build_kb` and `chat_reply` are importable on `app.routers.whatsapp_ai` (so tests can monkeypatch them).

- [ ] **Step 1: Write the failing test**

Create `backend/tests/test_wa_chat_route.py`:

```python
from fastapi.testclient import TestClient

from app.main import app
from app.auth import require_auth
from app.database import get_db
from app.models import ChatReply
import app.routers.whatsapp_ai as wa_router


def test_chat_route_returns_reply(monkeypatch):
    app.dependency_overrides[get_db] = lambda: None
    app.dependency_overrides[require_auth] = lambda: None
    monkeypatch.setattr(wa_router, "_build_kb", lambda db: ("KB MARKDOWN", []))
    monkeypatch.setattr(
        wa_router, "chat_reply",
        lambda message, kb: ChatReply(reply="Halo! Biaya SIM A ...", citations=["kursus-3"]),
    )
    try:
        client = TestClient(app)
        r = client.post("/api/wa/chat", json={"message": "berapa harga SIM A?"})
        assert r.status_code == 200
        body = r.json()
        assert body["reply"] == "Halo! Biaya SIM A ..."
        assert body["citations"] == ["kursus-3"]
    finally:
        app.dependency_overrides.clear()


def test_chat_route_requires_auth():
    # Stub get_db so no MySQL connection is attempted; leave require_auth real
    # so the missing token is rejected.
    app.dependency_overrides[get_db] = lambda: None
    try:
        client = TestClient(app)
        r = client.post("/api/wa/chat", json={"message": "halo"})
        assert r.status_code == 401
    finally:
        app.dependency_overrides.clear()
```

- [ ] **Step 2: Run test to verify it fails**

Run (from `backend/`): `python -m pytest tests/test_wa_chat_route.py -v`
Expected: FAIL — `AttributeError: module 'app.routers.whatsapp_ai' has no attribute ...` / `ModuleNotFoundError` (the router does not exist yet).

- [ ] **Step 3: Create the router**

Create `backend/app/routers/whatsapp_ai.py`:

```python
"""WhatsApp chatbot reply endpoint (internal AI service, Phase 3).

POST /api/wa/chat — the Go gateway calls this server-side from the WAHA webhook
to get a grounded, Indonesian reply for an inbound WhatsApp message. Requires an
authenticated NYAMPE token (the gateway mints a short-lived internal one, since
the webhook path has no user token to forward). The grounding is the same
knowledge base /knowledge-sync serves, reused via rag._build_kb."""
from fastapi import APIRouter, Depends
from pymysql.connections import Connection

from ..auth import require_auth
from ..database import get_db
from ..models import ChatReply, ChatRequest
from ..wa_ai import chat_reply
from .rag import _build_kb

router = APIRouter(prefix="/api/wa", tags=["whatsapp-ai"])


# require_auth is declared before get_db so an unauthenticated request is
# rejected without ever opening a DB connection.
@router.post("/chat", response_model=ChatReply)
def chat(body: ChatRequest, _: object = Depends(require_auth), db: Connection = Depends(get_db)):
    kb_markdown, _chunks = _build_kb(db)
    return chat_reply(body.message, kb_markdown)
```

- [ ] **Step 4: Register the router**

In `backend/app/main.py`, change the import (line 15) from:

```python
from .routers import rag, sessions
```

to:

```python
from .routers import rag, sessions, whatsapp_ai
```

Then add after `app.include_router(sessions.router)` (line 24):

```python
app.include_router(whatsapp_ai.router)
```

- [ ] **Step 5: Run test to verify it passes**

Run (from `backend/`): `python -m pytest tests/test_wa_chat_route.py -v`
Expected: PASS (2 passed).

- [ ] **Step 6: Verify the whole backend still imports cleanly**

Run (from `backend/`): `python -c "import app.main; print('ok')"`
Expected: prints `ok` (no import errors).

- [ ] **Step 7: Commit**

```bash
git add backend/app/routers/whatsapp_ai.py backend/app/main.py backend/tests/test_wa_chat_route.py
git commit -m "$(cat <<'EOF'
feat(whatsapp): POST /api/wa/chat grounded reply endpoint

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>
EOF
)"
```

---

### Task 3: Go internal AI client

**Files:**
- Create: `core/handlers/aiclient.go`
- Test: `core/handlers/aiclient_test.go`

**Interfaces:**
- Consumes: `aiServiceURL() string` (already defined in `core/handlers/aiproxy.go`, same package); `auth.GenerateToken(userID uint, role string, durationHours int) (string, error)`.
- Produces:
  - `type chatReply struct { Reply string; Citations []string }` (json: `reply`, `citations`)
  - `callChatbotAI(message string) (*chatReply, error)`

- [ ] **Step 1: Write the failing test**

Create `core/handlers/aiclient_test.go`:

```go
package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCallChatbotAIDecodesReply(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(b)
		gotBody = string(b)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"reply": "Biaya SIM A adalah Rp500.000.", "citations": []string{"kursus-3"},
		})
	}))
	defer srv.Close()
	t.Setenv("AI_SERVICE_URL", srv.URL)

	out, err := callChatbotAI("berapa harga SIM A?")
	if err != nil {
		t.Fatalf("callChatbotAI: %v", err)
	}
	if out.Reply != "Biaya SIM A adalah Rp500.000." {
		t.Errorf("reply = %q", out.Reply)
	}
	if len(out.Citations) != 1 || out.Citations[0] != "kursus-3" {
		t.Errorf("citations = %v", out.Citations)
	}
	if gotPath != "/api/wa/chat" {
		t.Errorf("path = %q", gotPath)
	}
	if !strings.HasPrefix(gotAuth, "Bearer ") {
		t.Errorf("missing bearer token, got %q", gotAuth)
	}
	if !strings.Contains(gotBody, "berapa harga SIM A?") {
		t.Errorf("body = %q", gotBody)
	}
}

func TestCallChatbotAIErrorsOnNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	t.Setenv("AI_SERVICE_URL", srv.URL)

	if _, err := callChatbotAI("halo"); err == nil {
		t.Fatal("expected error on 500, got nil")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run (from `core/`): `go test ./handlers/ -run TestCallChatbotAI -v`
Expected: FAIL — compile error `undefined: callChatbotAI`.

- [ ] **Step 3: Write the minimal implementation**

Create `core/handlers/aiclient.go`:

```go
package handlers

// Server-side client for the internal AI service's non-proxied endpoints.
// Unlike aiproxy.go (which streams a request straight through to the browser),
// the chatbot path is invoked from the WAHA webhook, which has no user token —
// so we mint a short-lived internal JWT and decode the JSON reply ourselves.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"handayani-core/auth"
)

type chatReply struct {
	Reply     string   `json:"reply"`
	Citations []string `json:"citations"`
}

type chatRequest struct {
	Message string `json:"message"`
}

var aiHTTPClient = &http.Client{Timeout: 30 * time.Second}

func callChatbotAI(message string) (*chatReply, error) {
	token, err := auth.GenerateToken(0, "manager", 1)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(chatRequest{Message: message})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, aiServiceURL()+"/api/wa/chat", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := aiHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ai /api/wa/chat: status %d", resp.StatusCode)
	}
	var out chatReply
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run (from `core/`): `go test ./handlers/ -run TestCallChatbotAI -v`
Expected: PASS (both subtests ok).

- [ ] **Step 5: Commit**

```bash
git add core/handlers/aiclient.go core/handlers/aiclient_test.go
git commit -m "$(cat <<'EOF'
feat(whatsapp): internal AI client for chatbot replies

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>
EOF
)"
```

---

### Task 4: Go chatbot orchestration

**Files:**
- Create: `core/handlers/chatbot.go`
- Test: `core/handlers/chatbot_test.go`

**Interfaces:**
- Consumes: `callChatbotAI` (Task 3); `WAClient *waha.Client` + `WAClient.SendText(chatID, text) (*waha.SendResult, error)` (existing); `database.DB`; `models.WhatsAppMessageLog`; `whatsapp.MessagePayload`.
- Produces:
  - `replyToChatbotMessage(p whatsapp.MessagePayload)` — orchestrator
  - `var chatbotDispatch = replyToChatbotMessage` — overridable seam used by the webhook
  - `chatbotFallbackText` and `chatbotTextOnlyNotice` constants

- [ ] **Step 1: Write the failing test**

Create `core/handlers/chatbot_test.go`:

```go
package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/waha"
	"handayani-core/whatsapp"
)

func stubWAHA(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": map[string]string{"_serialized": "MSG_OK"}})
	}))
	WAClient = waha.New(waha.Config{BaseURL: srv.URL, Session: "default"})
	return srv
}

func TestReplyToChatbotMessageSendsGroundedReply(t *testing.T) {
	setupWADB(t)
	wa := stubWAHA(t)
	defer wa.Close()

	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"reply": "Biaya kursus SIM A adalah Rp500.000.", "citations": []string{"kursus-3"},
		})
	}))
	defer ai.Close()
	t.Setenv("AI_SERVICE_URL", ai.URL)

	replyToChatbotMessage(whatsapp.MessagePayload{From: "628111222333@c.us", Body: "berapa harga SIM A?"})

	var logRec models.WhatsAppMessageLog
	if err := database.DB.Where("direction = ?", "outbound").First(&logRec).Error; err != nil {
		t.Fatalf("no outbound log: %v", err)
	}
	if logRec.Content != "Biaya kursus SIM A adalah Rp500.000." {
		t.Errorf("content = %q", logRec.Content)
	}
	if logRec.Status != "sent" {
		t.Errorf("status = %q, want sent", logRec.Status)
	}
	if logRec.Context != "chatbot" {
		t.Errorf("context = %q, want chatbot", logRec.Context)
	}
}

func TestReplyToChatbotMessageIgnoresGroups(t *testing.T) {
	setupWADB(t)
	wa := stubWAHA(t)
	defer wa.Close()

	replyToChatbotMessage(whatsapp.MessagePayload{From: "62000@g.us", Body: "halo grup"})

	var count int64
	database.DB.Model(&models.WhatsAppMessageLog{}).Count(&count)
	if count != 0 {
		t.Errorf("group message produced %d logs, want 0", count)
	}
}

func TestReplyToChatbotMessageFallsBackWhenAIDown(t *testing.T) {
	setupWADB(t)
	wa := stubWAHA(t)
	defer wa.Close()
	t.Setenv("AI_SERVICE_URL", "http://127.0.0.1:1") // unreachable

	replyToChatbotMessage(whatsapp.MessagePayload{From: "628999@c.us", Body: "halo"})

	var logRec models.WhatsAppMessageLog
	if err := database.DB.Where("direction = ?", "outbound").First(&logRec).Error; err != nil {
		t.Fatalf("no outbound log: %v", err)
	}
	if logRec.Content != chatbotFallbackText {
		t.Errorf("content = %q, want fallback", logRec.Content)
	}
	if logRec.Status != "sent" {
		t.Errorf("status = %q, want sent (fallback still delivered)", logRec.Status)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run (from `core/`): `go test ./handlers/ -run TestReplyToChatbotMessage -v`
Expected: FAIL — compile error `undefined: replyToChatbotMessage` / `undefined: chatbotFallbackText`.

- [ ] **Step 3: Write the minimal implementation**

Create `core/handlers/chatbot.go`:

```go
package handlers

// Reactive chatbot orchestration (Phase 3). Given an inbound DM, ask the AI
// service for a grounded reply, send it back via WAHA, and log the outbound
// message. Any AI failure degrades to a deterministic defer-to-human reply.
// Single-turn: no conversation state is read or written.

import (
	"log"
	"strings"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/whatsapp"
)

const chatbotFallbackText = "Maaf, saat ini kami belum dapat memproses pesan Anda secara otomatis. " +
	"Silakan hubungi tim kami melalui WhatsApp di 082191927620 atau 082193234971. \U0001f64f"

const chatbotTextOnlyNotice = "Maaf, saat ini saya hanya dapat memproses pesan teks. " +
	"Silakan ketik pertanyaan Anda. \U0001f64f"

// chatbotDispatch is the seam the webhook invokes; overridable in tests.
var chatbotDispatch = replyToChatbotMessage

func replyToChatbotMessage(p whatsapp.MessagePayload) {
	if strings.HasSuffix(p.From, "@g.us") {
		return // groups are out of scope this phase
	}

	text := chatbotFallbackText
	var citations []string
	switch {
	case strings.TrimSpace(p.Body) == "":
		text = chatbotTextOnlyNotice
	default:
		reply, err := callChatbotAI(p.Body)
		if err != nil {
			log.Printf("[chatbot] AI reply failed for %s: %v", p.From, err)
		} else if strings.TrimSpace(reply.Reply) != "" {
			text = reply.Reply
			citations = reply.Citations
		}
	}
	if len(citations) > 0 {
		// No ChatbotMessage table this phase — surface citations in the log only.
		log.Printf("[chatbot] reply to %s cited %v", p.From, citations)
	}

	logRec := models.WhatsAppMessageLog{
		Direction:   "outbound",
		ChatID:      p.From,
		PhoneNumber: strings.TrimSuffix(p.From, "@c.us"),
		MessageType: "text",
		Content:     text,
		Status:      "pending",
		Context:     "chatbot",
	}
	database.DB.Create(&logRec)

	res, err := WAClient.SendText(p.From, text)
	if err != nil {
		msg := err.Error()
		database.DB.Model(&logRec).Updates(map[string]interface{}{"status": "failed", "error_detail": &msg})
		return
	}
	id := res.MessageID()
	database.DB.Model(&logRec).Updates(map[string]interface{}{"status": "sent", "waha_message_id": &id})
}
```

- [ ] **Step 4: Run test to verify it passes**

Run (from `core/`): `go test ./handlers/ -run TestReplyToChatbotMessage -v`
Expected: PASS (3 subtests ok).

- [ ] **Step 5: Commit**

```bash
git add core/handlers/chatbot.go core/handlers/chatbot_test.go
git commit -m "$(cat <<'EOF'
feat(whatsapp): chatbot orchestration (grounded reply + outbound log)

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>
EOF
)"
```

---

### Task 5: Wire inbound DMs into the chatbot

**Files:**
- Modify: `core/handlers/whatsapp_webhook.go:62-75` (the `case "message":` block)
- Test: `core/handlers/chatbot_test.go` (append the two webhook tests below)

**Interfaces:**
- Consumes: `chatbotDispatch` (Task 4); existing `WAWebhook` handler, `whatsapp.WebhookEnvelope`, `whatsapp.MessagePayload`.
- Produces: no new exported symbols — the webhook now calls `go chatbotDispatch(p)` for each inbound non-self message.

- [ ] **Step 1: Write the failing test**

Append to `core/handlers/chatbot_test.go`:

```go
func postWebhook(t *testing.T, payload map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	env := map[string]any{"event": "message", "session": "default", "payload": payload}
	body, _ := json.Marshal(env)
	r := gin.New()
	r.POST("/api/webhooks/whatsapp", WAWebhook)
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/whatsapp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("webhook status = %d body %s", w.Code, w.Body.String())
	}
}

func TestWebhookDispatchesInboundDM(t *testing.T) {
	setupWADB(t)
	t.Setenv("WAHA_HMAC_KEY", "") // skip signature verification in the test

	called := make(chan whatsapp.MessagePayload, 1)
	orig := chatbotDispatch
	chatbotDispatch = func(p whatsapp.MessagePayload) { called <- p }
	defer func() { chatbotDispatch = orig }()

	postWebhook(t, map[string]any{"id": "M1", "from": "628111@c.us", "fromMe": false, "body": "halo"})

	select {
	case p := <-called:
		if p.Body != "halo" {
			t.Errorf("dispatched body = %q", p.Body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("chatbot was not dispatched")
	}

	var count int64
	database.DB.Model(&models.WhatsAppMessageLog{}).Where("direction = ?", "inbound").Count(&count)
	if count != 1 {
		t.Errorf("inbound logs = %d, want 1", count)
	}
}

func TestWebhookDoesNotDispatchOwnMessages(t *testing.T) {
	setupWADB(t)
	t.Setenv("WAHA_HMAC_KEY", "")

	called := make(chan whatsapp.MessagePayload, 1)
	orig := chatbotDispatch
	chatbotDispatch = func(p whatsapp.MessagePayload) { called <- p }
	defer func() { chatbotDispatch = orig }()

	postWebhook(t, map[string]any{"id": "M2", "from": "628111@c.us", "fromMe": true, "body": "balasan kami"})

	select {
	case <-called:
		t.Fatal("dispatched a fromMe message")
	case <-time.After(300 * time.Millisecond):
		// expected: no dispatch
	}
}
```

Add these imports to the existing `import (...)` block at the top of `core/handlers/chatbot_test.go`: `"bytes"`, `"time"`, and `"github.com/gin-gonic/gin"`.

- [ ] **Step 2: Run test to verify it fails**

Run (from `core/`): `go test ./handlers/ -run TestWebhook -v`
Expected: FAIL — `TestWebhookDispatchesInboundDM` times out ("chatbot was not dispatched"), because the webhook does not call `chatbotDispatch` yet.

- [ ] **Step 3: Write the minimal implementation**

In `core/handlers/whatsapp_webhook.go`, replace the `case "message":` block (currently ending after the inbound `database.DB.Create(...)`) with:

```go
	case "message":
		var p whatsapp.MessagePayload
		_ = json.Unmarshal(env.Payload, &p)
		if p.FromMe { // ignore our own messages
			break
		}
		// Log the inbound message. Dedup is enforced by the unique index on
		// waha_message_id.
		msgID := p.ID
		database.DB.Create(&models.WhatsAppMessageLog{
			Direction: "inbound", ChatID: p.From, MessageType: "text",
			Content: p.Body, Status: "delivered", Context: "chatbot",
			WahaMessageID: &msgID,
		})
		// Phase 3: reply asynchronously so the webhook ACKs WAHA immediately and
		// the (multi-second) Gemini round-trip does not delay it.
		go chatbotDispatch(p)
```

- [ ] **Step 4: Run test to verify it passes**

Run (from `core/`): `go test ./handlers/ -run TestWebhook -v`
Expected: PASS (both webhook tests ok).

- [ ] **Step 5: Run the full Go + Python suites and build**

Run (from `core/`): `go build ./... && go vet ./... && go test ./...`
Expected: build/vet clean; all packages pass.

Run (from `backend/`): `python -m pytest -v`
Expected: all tests pass.

- [ ] **Step 6: Commit**

```bash
git add core/handlers/whatsapp_webhook.go core/handlers/chatbot_test.go
git commit -m "$(cat <<'EOF'
feat(whatsapp): dispatch inbound DMs to the grounded chatbot

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>
EOF
)"
```

---

## Manual verification (after all tasks)

With MySQL + WAHA running and a paired number (Phases 1–2), and `GEMINI_API_KEY` set in `backend/.env`:

1. Start the AI service: `cd backend && uvicorn app.main:app --reload --port 8081`
2. Start the gateway: `cd core && go run .`
3. From another WhatsApp number, send the paired number: *"Berapa biaya kursus SIM A?"*
4. Expect a grounded Indonesian reply within a few seconds.
5. In the dashboard WhatsApp page (message log) or via `GET /api/admin/whatsapp/messages`, confirm one `inbound` (context `chatbot`) and one `outbound` (context `chatbot`, status `sent`) row.
6. Send an out-of-scope question (e.g. *"Cuaca hari ini?"*) → expect the defer-to-human reply with the contact numbers.
7. Stop the AI service and send another message → expect the `chatbotFallbackText` defer reply (graceful degradation), still logged as `outbound`/`sent`.

---

## Self-review notes

- **Spec coverage (§8 narrowed to grounded-Q&A):** §8.1 flow → Tasks 4–5; §8.2 orchestrator → Task 4 (single-turn subset); §8.3 `/api/wa/chat` → Task 2; §8.4 prompt → Task 1; §8.6 graceful degradation → fallback in Tasks 1 & 4. Deferred by scope decision: §8.5 lead capture, multi-turn memory, manager kill-switch.
- **Citations:** returned by the AI and logged for audit; not shown to the customer and not persisted to `ChatbotMessage` (deferred). Reply text is clean per the prompt rule.
- **Async dispatch:** the webhook ACKs immediately; the reply runs in a goroutine. Tests use the `chatbotDispatch` seam to stay race-free.
- **No new env vars; no schema changes** (the chatbot tables already exist and stay dormant).
