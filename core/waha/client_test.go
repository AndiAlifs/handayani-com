package waha

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testClient(srv *httptest.Server) *Client {
	return New(Config{BaseURL: srv.URL, APIKey: "k", Session: "default"})
}

func TestGetSession(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			t.Errorf("missing api key header")
		}
		if r.URL.Path != "/api/sessions/default" {
			t.Errorf("path = %q", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"name": "default", "status": "WORKING",
			"me": map[string]string{"id": "628111@c.us", "pushName": "Biz"},
		})
	}))
	defer srv.Close()
	s, err := testClient(srv).GetSession()
	if err != nil || s.Status != "WORKING" || s.Me.PushName != "Biz" {
		t.Fatalf("got %+v err %v", s, err)
	}
}

func TestSendTextNormalizesID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/sendText" {
			t.Errorf("path = %q", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		var req SendTextReq
		json.Unmarshal(body, &req)
		if req.ChatID != "628999@c.us" || req.Session != "default" {
			t.Errorf("req = %+v", req)
		}
		// WEBJS shape: nested id._serialized
		json.NewEncoder(w).Encode(map[string]any{"id": map[string]string{"_serialized": "MSG_1"}})
	}))
	defer srv.Close()
	res, err := testClient(srv).SendText("628999@c.us", "hi")
	if err != nil || res.MessageID() != "MSG_1" {
		t.Fatalf("got %+v err %v", res, err)
	}
}

func TestSendTextNowebID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"key": map[string]string{"id": "K_2"}})
	}))
	defer srv.Close()
	res, _ := testClient(srv).SendText("628@c.us", "hi")
	if res.MessageID() != "K_2" {
		t.Fatalf("noweb id = %q", res.MessageID())
	}
}

func TestPhoneToChatID(t *testing.T) {
	if got := PhoneToChatID("0812-345"); got != "62812345@c.us" {
		t.Fatalf("chatID = %q", got)
	}
}

func TestErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad", http.StatusInternalServerError)
	}))
	defer srv.Close()
	if _, err := testClient(srv).GetSession(); err == nil {
		t.Fatal("expected error on 500")
	}
}

// WAHA answers POST /api/sessions/{name}/start with 404 until the session has
// been registered with POST /api/sessions, so StartSession must do both.
func TestStartSessionCreatesMissingSession(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/api/sessions":
			body, _ := io.ReadAll(r.Body)
			var req createSessionReq
			json.Unmarshal(body, &req)
			if req.Name != "default" {
				t.Errorf("create name = %q", req.Name)
			}
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{"name": "default", "status": "STARTING"})
		case "/api/sessions/default/start":
			json.NewEncoder(w).Encode(map[string]any{"name": "default", "status": "SCAN_QR_CODE"})
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer srv.Close()

	s, err := testClient(srv).StartSession()
	if err != nil || s.Status != "SCAN_QR_CODE" {
		t.Fatalf("got %+v err %v", s, err)
	}
	if len(calls) != 2 || calls[0] != "POST /api/sessions" || calls[1] != "POST /api/sessions/default/start" {
		t.Fatalf("calls = %v", calls)
	}
}

// A session WAHA already knows answers the create with 422; that is success.
func TestStartSessionToleratesExistingSession(t *testing.T) {
	started := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/sessions" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			json.NewEncoder(w).Encode(map[string]any{
				"message": "Session 'default' already exists. Use PUT to update it.",
			})
			return
		}
		started = true
		json.NewEncoder(w).Encode(map[string]any{"name": "default", "status": "WORKING"})
	}))
	defer srv.Close()

	s, err := testClient(srv).StartSession()
	if err != nil || s.Status != "WORKING" {
		t.Fatalf("got %+v err %v", s, err)
	}
	if !started {
		t.Fatal("start was never called after the 422")
	}
}

// Any other create failure aborts — starting would only 404 anyway.
func TestStartSessionPropagatesCreateFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/sessions" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		t.Errorf("start must not run after a failed create")
	}))
	defer srv.Close()

	if _, err := testClient(srv).StartSession(); err == nil {
		t.Fatal("expected an error")
	}
}
