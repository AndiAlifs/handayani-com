package waha

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Client wraps the WAHA HTTP API. Construct with New.
type Client struct {
	BaseURL string
	APIKey  string
	Session string
	HTTP    *http.Client
}

func New(c Config) *Client {
	return &Client{
		// Trailing slashes off: every path below starts with one, and a
		// doubled "//api/..." does not match WAHA's routes. The settings
		// screen normalises what it stores; this covers WAHA_URL too.
		BaseURL: strings.TrimRight(c.BaseURL, "/"),
		APIKey:  c.APIKey,
		Session: c.Session,
		HTTP: &http.Client{
			Timeout:   30 * time.Second,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
	}
}

// maxErrorBodyBytes caps how much of a non-2xx response is kept. Enough to
// carry WAHA's actual message, far short of its stack traces.
const maxErrorBodyBytes = 2048

// APIError is a non-2xx response from WAHA. Callers that must branch on the
// status (e.g. "session already exists") unwrap it with errors.As; everyone
// else just sees the message, which is what lands in error_detail.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("waha %s %s: %d %s", e.Method, e.Path, e.StatusCode, e.Body)
}

// do issues a JSON request, attaching X-Api-Key, and decodes into out (if non-nil).
// A non-2xx response is returned as an error so callers can degrade gracefully.
func (c *Client) do(method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	if c.APIKey != "" {
		req.Header.Set("X-Api-Key", c.APIKey)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		// Capped, not ReadAll: WAHA answers a failed send with a multi-kilobyte
		// blob (a full Puppeteer stack trace, plus an echo of the request body).
		// Reading it whole put an unbounded string into every caller's error —
		// which is what overflowed the varchar(512) error_detail column and
		// froze message-log rows at "pending". Cap it here so every caller
		// benefits, not just the one that writes to that column.
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		return &APIError{Method: method, Path: path, StatusCode: resp.StatusCode, Body: string(b)}
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func (c *Client) GetSession() (*SessionInfo, error) {
	var s SessionInfo
	err := c.do(http.MethodGet, "/api/sessions/"+c.Session, nil, &s)
	return &s, err
}

func (c *Client) sessionAction(action string) (*SessionInfo, error) {
	var s SessionInfo
	err := c.do(http.MethodPost, "/api/sessions/"+c.Session+"/"+action, nil, &s)
	return &s, err
}

// StartSession starts the configured session, registering it with WAHA first if
// WAHA does not know it yet. WAHA answers /start with 404 on an unknown session
// (so a fresh volume could never be paired by calling /start alone) and answers
// the create with 422 once it exists — both outcomes are success here.
func (c *Client) StartSession() (*SessionInfo, error) {
	if err := c.ensureSession(); err != nil {
		return nil, err
	}
	return c.sessionAction("start")
}

// ensureSession registers the session with WAHA, idempotently.
func (c *Client) ensureSession() error {
	err := c.do(http.MethodPost, "/api/sessions", createSessionReq{Name: c.Session}, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnprocessableEntity {
		return nil // already exists
	}
	return err
}

func (c *Client) StopSession() (*SessionInfo, error)    { return c.sessionAction("stop") }
func (c *Client) RestartSession() (*SessionInfo, error) { return c.sessionAction("restart") }
func (c *Client) LogoutSession() (*SessionInfo, error)  { return c.sessionAction("logout") }

func (c *Client) GetMe() (*MeInfo, error) {
	var m MeInfo
	err := c.do(http.MethodGet, "/api/sessions/"+c.Session+"/me", nil, &m)
	return &m, err
}

// GetQR returns the QR image bytes and its content-type for the pairing screen.
func (c *Client) GetQR() ([]byte, string, error) {
	u := fmt.Sprintf("%s/api/%s/auth/qr?format=image", c.BaseURL, url.PathEscape(c.Session))
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	if c.APIKey != "" {
		req.Header.Set("X-Api-Key", c.APIKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("waha qr: %d", resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/png"
	}
	return b, ct, err
}

// SendImage posts an image with a caption. The bytes travel inline as base64
// rather than as a URL: WAHA would have to reach the gateway to fetch a URL,
// and the gateway is not necessarily routable from wherever WAHA runs.
func (c *Client) SendImage(chatID, caption, filename, mimeType string, data []byte) (*SendResult, error) {
	var res SendResult
	err := c.do(http.MethodPost, "/api/sendImage", SendImageReq{
		ChatID:  chatID,
		Caption: caption,
		Session: c.Session,
		File: sendFile{
			MimeType: mimeType,
			FileName: filename,
			Data:     base64.StdEncoding.EncodeToString(data),
		},
	}, &res)
	return &res, err
}

func (c *Client) SendText(chatID, text string) (*SendResult, error) {
	var res SendResult
	err := c.do(http.MethodPost, "/api/sendText",
		SendTextReq{ChatID: chatID, Text: text, Session: c.Session}, &res)
	return &res, err
}
