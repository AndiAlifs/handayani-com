package handlers

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"handayani-core/models"
	"handayani-core/waha"
)

func envCfg() waha.Config {
	return waha.Config{
		BaseURL: "http://waha:3000",
		APIKey:  "env-key",
		Session: "default",
		HMACKey: "env-hmac",
	}
}

func TestMergeWAConfigStoredWins(t *testing.T) {
	got := mergeWAConfig(envCfg(), models.WhatsAppConfig{
		BaseURL:     "https://waha.example.com",
		APIKey:      "db-key",
		HMACKey:     "db-hmac",
		SessionName: "biz",
	})
	want := waha.Config{
		BaseURL: "https://waha.example.com",
		APIKey:  "db-key",
		Session: "biz",
		HMACKey: "db-hmac",
	}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

// A blank stored field must fall through to the environment, so clearing one
// reverts it rather than blanking the live config.
func TestMergeWAConfigBlankFallsBackToEnv(t *testing.T) {
	got := mergeWAConfig(envCfg(), models.WhatsAppConfig{BaseURL: "https://only-host"})
	if got.BaseURL != "https://only-host" {
		t.Errorf("baseURL = %q", got.BaseURL)
	}
	if got.APIKey != "env-key" || got.HMACKey != "env-hmac" || got.Session != "default" {
		t.Errorf("blank fields did not fall back: %+v", got)
	}
}

func TestMergeWAConfigEmptyRowIsPureEnv(t *testing.T) {
	if got := mergeWAConfig(envCfg(), models.WhatsAppConfig{}); got != envCfg() {
		t.Fatalf("got %+v", got)
	}
}

// The browser never receives the secrets, so it cannot echo them back on save:
// a blank secret field means "keep what is stored", not "erase it".
func TestApplyWAConfigReqKeepsBlankSecrets(t *testing.T) {
	stored := models.WhatsAppConfig{APIKey: "kept-key", HMACKey: "kept-hmac", BaseURL: "http://old"}
	got := applyWAConfigReq(stored, waConfigReq{BaseURL: "http://new", APIKey: "  ", HMACKey: ""})
	if got.APIKey != "kept-key" || got.HMACKey != "kept-hmac" {
		t.Fatalf("secrets clobbered: %+v", got)
	}
	if got.BaseURL != "http://new" {
		t.Fatalf("baseURL = %q", got.BaseURL)
	}
}

func TestApplyWAConfigReqReplacesSuppliedSecret(t *testing.T) {
	got := applyWAConfigReq(models.WhatsAppConfig{APIKey: "old"}, waConfigReq{APIKey: " new "})
	if got.APIKey != "new" {
		t.Fatalf("apiKey = %q", got.APIKey)
	}
}

func TestValidateWAConfig(t *testing.T) {
	cases := []struct {
		name    string
		req     waConfigReq
		wantErr bool
	}{
		{"blank host is the env fallback", waConfigReq{}, false},
		{"https host", waConfigReq{BaseURL: "https://waha.example.com"}, false},
		{"http host with port", waConfigReq{BaseURL: "http://waha:3000"}, false},
		{"no scheme", waConfigReq{BaseURL: "waha.example.com"}, true},
		{"wrong scheme", waConfigReq{BaseURL: "ftp://waha.example.com"}, true},
		{"scheme without host", waConfigReq{BaseURL: "http://"}, true},
		{"session with space", waConfigReq{SessionName: "my session"}, true},
		{"session with slash", waConfigReq{SessionName: "a/b"}, true},
		{"plain session", waConfigReq{SessionName: "default"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validateWAConfig(tc.req) != ""; got != tc.wantErr {
				t.Fatalf("error=%v, want %v (%q)", got, tc.wantErr, validateWAConfig(tc.req))
			}
		})
	}
}

func TestWAConfigSourceLabels(t *testing.T) {
	got := waConfigSource(models.WhatsAppConfig{BaseURL: "http://x", APIKey: "k"})
	want := map[string]string{"baseUrl": "db", "apiKey": "db", "hmacKey": "env", "sessionName": "env"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("source[%s] = %q want %q", k, got[k], v)
		}
	}
}

// Neither the stored row nor the view may serialize a secret — this is the
// guarantee that lets the settings screen exist at all.
func TestSecretsNeverSerialize(t *testing.T) {
	row, err := json.Marshal(models.WhatsAppConfig{APIKey: "SUPERSECRET", HMACKey: "HMACSECRET"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := json.Marshal(newWAConfigView(
		waha.Config{APIKey: "SUPERSECRET", HMACKey: "HMACSECRET"},
		models.WhatsAppConfig{APIKey: "SUPERSECRET"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{row, view} {
		if strings.Contains(string(b), "SECRET") {
			t.Fatalf("secret leaked into JSON: %s", b)
		}
	}
	if !strings.Contains(string(view), `"apiKeySet":true`) {
		t.Errorf("view should still report the key as set: %s", view)
	}
}

// A settings save swaps the live client while requests are in flight; run this
// under -race to prove the lock actually covers it.
func TestWAClientSwapIsRaceFree(t *testing.T) {
	SetWAClient(waha.New(envCfg()))
	var wg sync.WaitGroup
	stop := make(chan struct{})

	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					if c := WA(); c == nil || c.BaseURL == "" {
						t.Error("observed a torn client")
						return
					}
					_ = WAHMACKey()
				}
			}
		}()
	}
	for i := 0; i < 200; i++ {
		SetWAClient(waha.New(envCfg()))
	}
	close(stop)
	wg.Wait()
}
