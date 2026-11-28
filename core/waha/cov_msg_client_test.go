package waha

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// msgRequest is one call a fake WAHA received.
type msgRequest struct {
	Method, Path, RawQuery, EscapedPath string
	APIKey, ContentType                 string
	Body                                []byte
}

// msgFake starts a WAHA stand-in that records every request and answers with h.
func msgFake(t *testing.T, h http.HandlerFunc) (*httptest.Server, func() []msgRequest) {
	t.Helper()
	var (
		mu   sync.Mutex
		reqs []msgRequest
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, msgRequest{
			Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery, EscapedPath: r.URL.EscapedPath(),
			APIKey: r.Header.Get("X-Api-Key"), ContentType: r.Header.Get("Content-Type"), Body: b,
		})
		mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []msgRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]msgRequest(nil), reqs...)
	}
}

func msgClient(srv *httptest.Server) *Client {
	return New(Config{BaseURL: srv.URL, APIKey: "k", Session: "default"})
}

func msgJSON(v any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(v) }
}

// Stop, restart and logout each POST to their own action path, carry the API
// key, send no JSON body, and decode the session WAHA reports back.
func TestMsgSessionActionsPostToTheirPaths(t *testing.T) {
	srv, reqs := msgFake(t, msgJSON(map[string]any{"name": "default", "status": "STOPPED"}))
	c := msgClient(srv)

	for _, tc := range []struct {
		action string
		call   func() (*SessionInfo, error)
	}{
		{"stop", c.StopSession},
		{"restart", c.RestartSession},
		{"logout", c.LogoutSession},
	} {
		s, err := tc.call()
		if err != nil || s.Status != "STOPPED" || s.Name != "default" {
			t.Fatalf("%s: got %+v err %v", tc.action, s, err)
		}
		got := reqs()[len(reqs())-1]
		if got.Method != http.MethodPost || got.Path != "/api/sessions/default/"+tc.action {
			t.Fatalf("%s: request = %s %s", tc.action, got.Method, got.Path)
		}
		if got.APIKey != "k" {
			t.Fatalf("%s: X-Api-Key = %q", tc.action, got.APIKey)
		}
		// No body, so no JSON content type either.
		if got.ContentType != "" || len(got.Body) != 0 {
			t.Fatalf("%s: unexpected body %q (%s)", tc.action, got.Body, got.ContentType)
		}
	}
}

func TestMsgGetMeDecodesTheAccount(t *testing.T) {
	srv, reqs := msgFake(t, msgJSON(map[string]string{"id": "628111@c.us", "pushName": "YPA"}))
	me, err := msgClient(srv).GetMe()
	if err != nil || me.ID != "628111@c.us" || me.PushName != "YPA" {
		t.Fatalf("got %+v err %v", me, err)
	}
	if r := reqs()[0]; r.Method != http.MethodGet || r.Path != "/api/sessions/default/me" {
		t.Fatalf("request = %s %s", r.Method, r.Path)
	}
}

func TestMsgListSessionsReturnsEverySession(t *testing.T) {
	srv, reqs := msgFake(t, msgJSON([]map[string]string{
		{"name": "default", "status": "WORKING"}, {"name": "sales", "status": "STOPPED"},
	}))
	got, err := msgClient(srv).ListSessions()
	if err != nil || len(got) != 2 || got[1].Name != "sales" || got[0].Status != "WORKING" {
		t.Fatalf("got %+v err %v", got, err)
	}
	if r := reqs()[0]; r.Method != http.MethodGet || r.Path != "/api/sessions" {
		t.Fatalf("request = %s %s", r.Method, r.Path)
	}
}

// The QR comes back as raw image bytes with WAHA's content type, from a URL
// whose session segment is path-escaped.
func TestMsgGetQRReturnsImageBytes(t *testing.T) {
	png := []byte("\x89PNG-fake")
	srv, reqs := msgFake(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(png)
	})
	c := New(Config{BaseURL: srv.URL, APIKey: "k", Session: "my session"})

	b, ct, err := c.GetQR()
	if err != nil || string(b) != string(png) || ct != "image/jpeg" {
		t.Fatalf("got %q %q err %v", b, ct, err)
	}
	r := reqs()[0]
	if r.EscapedPath != "/api/my%20session/auth/qr" || r.RawQuery != "format=image" {
		t.Fatalf("request = %s ? %s", r.EscapedPath, r.RawQuery)
	}
	if r.APIKey != "k" {
		t.Fatalf("X-Api-Key = %q", r.APIKey)
	}
}

// A response with no content type at all is still served as a PNG, which is
// what WAHA produces for format=image.
func TestMsgGetQRDefaultsToPNG(t *testing.T) {
	srv, reqs := msgFake(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header()["Content-Type"] = nil // suppress the server's sniffing
		_, _ = w.Write([]byte("bytes"))
	})
	c := New(Config{BaseURL: srv.URL, Session: "default"}) // no API key

	b, ct, err := c.GetQR()
	if err != nil || string(b) != "bytes" || ct != "image/png" {
		t.Fatalf("got %q %q err %v", b, ct, err)
	}
	if r := reqs()[0]; r.APIKey != "" {
		t.Fatalf("sent an API key that was never configured: %q", r.APIKey)
	}
}

func TestMsgGetQRErrors(t *testing.T) {
	srv, _ := msgFake(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no qr while WORKING", http.StatusNotFound)
	})
	if _, _, err := msgClient(srv).GetQR(); err == nil || err.Error() != "waha qr: 404" {
		t.Fatalf("404: err = %v", err)
	}

	down := httptest.NewServer(http.NotFoundHandler())
	c := msgClient(down)
	down.Close()
	if b, ct, err := c.GetQR(); err == nil || b != nil || ct != "" {
		t.Fatalf("unreachable WAHA: got %q %q err %v", b, ct, err)
	}
}

// The image travels inline as base64 alongside its metadata and caption.
func TestMsgSendImagePostsInlineFile(t *testing.T) {
	data := []byte{0x89, 'P', 'N', 'G', 0, 1, 2}
	srv, reqs := msgFake(t, msgJSON(map[string]any{"key": map[string]string{"id": "IMG_1"}}))

	res, err := msgClient(srv).SendImage("628999@c.us", "QR Anda", "qr.png", "image/png", data)
	if err != nil || res.MessageID() != "IMG_1" {
		t.Fatalf("got %+v err %v", res, err)
	}
	r := reqs()[0]
	if r.Method != http.MethodPost || r.Path != "/api/sendImage" || r.ContentType != "application/json" {
		t.Fatalf("request = %s %s (%s)", r.Method, r.Path, r.ContentType)
	}
	var body struct {
		ChatID, Caption, Session string
		File                     struct{ Mimetype, Filename, Data string }
	}
	if err := json.Unmarshal(r.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body.ChatID != "628999@c.us" || body.Caption != "QR Anda" || body.Session != "default" {
		t.Fatalf("body = %+v", body)
	}
	decoded, err := base64.StdEncoding.DecodeString(body.File.Data)
	if err != nil || string(decoded) != string(data) {
		t.Fatalf("file data = %q (%v)", body.File.Data, err)
	}
	if body.File.Mimetype != "image/png" || body.File.Filename != "qr.png" {
		t.Fatalf("file = %+v", body.File)
	}
}

// A WAHA error comes back as an *APIError carrying the method, path and
// status, with the body capped so a stack trace cannot flood a log column.
func TestMsgAPIErrorIsTypedAndCapped(t *testing.T) {
	huge := strings.Repeat("x", 5000)
	srv, _ := msgFake(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, huge)
	})

	_, err := msgClient(srv).SendText("628@c.us", "hi")
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v (%T), want *APIError", err, err)
	}
	if apiErr.Method != http.MethodPost || apiErr.Path != "/api/sendText" || apiErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("apiErr = %+v", apiErr)
	}
	if len(apiErr.Body) != maxErrorBodyBytes {
		t.Fatalf("body kept %d bytes, want the %d-byte cap", len(apiErr.Body), maxErrorBodyBytes)
	}
	want := "waha POST /api/sendText: 502 " + strings.Repeat("x", maxErrorBodyBytes)
	if apiErr.Error() != want {
		t.Fatalf("Error() = %.60q…", apiErr.Error())
	}
}

// The transport-level failures surface as errors without a request ever
// reaching WAHA.
func TestMsgDoFailsBeforeOrWithoutWAHA(t *testing.T) {
	srv, reqs := msgFake(t, msgJSON(map[string]string{}))

	// A body that cannot be marshalled.
	if err := msgClient(srv).do(http.MethodPost, "/api/x", make(chan int), nil); err == nil {
		t.Fatal("unmarshallable body: expected an error")
	}
	// A base URL that cannot form a request.
	bad := New(Config{BaseURL: "http://bad\x7fhost", Session: "default"})
	if _, err := bad.GetSession(); err == nil {
		t.Fatal("malformed base URL: expected an error")
	}
	if n := len(reqs()); n != 0 {
		t.Fatalf("WAHA received %d request(s); none should have been sent", n)
	}

	// A WAHA that is not there.
	down := httptest.NewServer(http.NotFoundHandler())
	c := msgClient(down)
	down.Close()
	if _, err := c.ListSessions(); err == nil {
		t.Fatal("unreachable WAHA: expected an error")
	}
}

// With no output target a 2xx body is ignored rather than decoded, so a
// non-JSON success does not read as a failure.
func TestMsgDoWithoutOutIgnoresBody(t *testing.T) {
	srv, reqs := msgFake(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "not json at all")
	})
	if err := msgClient(srv).do(http.MethodPost, "/api/sessions", createSessionReq{Name: "x"}, nil); err != nil {
		t.Fatalf("err = %v", err)
	}
	if r := reqs()[0]; r.ContentType != "application/json" || !strings.Contains(string(r.Body), `"name":"x"`) {
		t.Fatalf("request = %+v", r)
	}
}

func TestMsgMessageIDOfNilResultIsEmpty(t *testing.T) {
	var r *SendResult
	if got := r.MessageID(); got != "" {
		t.Fatalf("nil result id = %q", got)
	}
}

func TestMsgNormalizePhoneForms(t *testing.T) {
	cases := map[string]string{
		"0812-3456":     "628123456",
		"+62 812 3456":  "628123456",
		"812 3456":      "628123456", // bare subscriber number gains the country code
		"+62 0812-3456": "628123456", // trunk zero after the country code is dropped
		"  6281234  ":   "6281234",
		"62-0812-34-56": "628123456",
		// The two forms the old space/hyphen/plus stripping got wrong.
		"(0812) 3456-7890": "6281234567890",
		"0062 812 3456":    "628123456",
	}
	for in, want := range cases {
		if got := NormalizePhone(in); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}
