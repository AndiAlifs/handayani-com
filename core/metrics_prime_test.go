package main

import (
	"testing"

	"handayani-core/observability"
)

func TestNewRouterPrimesAIProxyErrorSeries(t *testing.T) {
	pplMainDB(t)
	t.Setenv("JWT_SECRET", "prime-router-secret")
	t.Setenv("TRUSTED_PROXIES", "")
	newRouter()

	fams, err := observability.Registry.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	got := map[string]bool{}
	for _, fam := range fams {
		if fam.GetName() != "handayani_ai_proxy_errors_total" {
			continue
		}
		for _, m := range fam.GetMetric() {
			for _, lp := range m.GetLabel() {
				if lp.GetName() == "route" {
					got[lp.GetValue()] = true
				}
			}
		}
	}
	for _, want := range []string{"/api/sessions/:id/analyze", "/api/rag/knowledge-sync", "/api/rag/knowledge-sync.json"} {
		if !got[want] {
			t.Errorf("no handayani_ai_proxy_errors_total{route=%q}; have %v", want, got)
		}
	}
}
