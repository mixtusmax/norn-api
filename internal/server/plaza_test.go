package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicModelPlazaProvidersCatalogAndVersionedUpstreams(t *testing.T) {
	var seenPath, seenAPIKeyHeader string
	mockUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenAPIKeyHeader = r.Header.Get("api-key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl_p","object":"chat.completion","model":"glm-4.5","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":20,"completion_tokens":10}}`))
	}))
	defer mockUp.Close()

	srv := newE2EServer(t, true)
	adminCookie, _ := setupRootAdmin(t, srv)

	// 1. Public /api/v1/plaza works WITHOUT authentication cookie and leaks zero secrets
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/plaza", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("public /api/v1/plaza expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var plaza struct {
		Models []struct {
			ID                string `json:"id"`
			Provider          string `json:"provider"`
			Routed            bool   `json:"routed"`
			AvailableChannels int    `json:"available_channels"`
		} `json:"models"`
		Vendors []struct {
			Name       string `json:"name"`
			ModelCount int    `json:"model_count"`
		} `json:"vendors"`
		Providers []struct {
			ID       string `json:"id"`
			Category string `json:"category"`
		} `json:"providers"`
		RoutedTotal int `json:"routed_total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &plaza); err != nil {
		t.Fatalf("unmarshal plaza failed: %v", err)
	}
	if len(plaza.Models) < 30 {
		t.Fatalf("expected >=30 seeded plaza models, got %d", len(plaza.Models))
	}
	if len(plaza.Vendors) < 12 {
		t.Fatalf("expected >=12 vendors, got %d", len(plaza.Vendors))
	}
	if len(plaza.Providers) < 38 {
		t.Fatalf("expected >=38 curated upstream providers, got %d", len(plaza.Providers))
	}
	if plaza.RoutedTotal != 0 {
		t.Fatalf("expected 0 routed models before creating channels, got %d", plaza.RoutedTotal)
	}

	// 2. Add a Zhipu v4-style channel (/api/paas/v4) + Azure channel and verify smart URL/auth + live plaza routed status
	chReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{"name":"zhipu-v4","provider":"zhipu","protocol":"openai_chat","base_url":"`+mockUp.URL+`/api/paas/v4","api_key":"sk-zhipu-secret","groups":["enterprise"],"models":["glm-4.5","glm-*"],"status":"healthy","priority":10,"weight":100}`))
	chReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, chReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create zhipu channel failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify /api/v1/plaza now reports glm-4.5 as routed=true and never exposes upstream secret/base_url
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/plaza", nil))
	if strings.Contains(rec.Body.String(), "sk-zhipu-secret") || strings.Contains(rec.Body.String(), mockUp.URL) {
		t.Fatalf("public /api/v1/plaza leaked upstream secret or base URL!")
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &plaza)
	foundGLM := false
	for _, m := range plaza.Models {
		if m.ID == "glm-4.5" && m.Routed && m.AvailableChannels == 1 {
			foundGLM = true
		}
	}
	if !foundGLM {
		t.Fatalf("expected glm-4.5 routed=true with 1 channel in plaza response")
	}

	// Invoke glm-4.5 through gateway -> must hit /api/paas/v4/chat/completions (NO bogus /v1 injected!)
	kReq := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewBufferString(`{"name":"plaza-k","tenant_group":"enterprise","allowed_models":["*"],"cap_usd":0,"rpm_limit":120}`))
	kReq.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, kReq)
	var kOut struct{ RawSecret string `json:"raw_secret"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &kOut)

	gwReq := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"glm-4.5","messages":[{"role":"user","content":"hi"}]}`))
	gwReq.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gwReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("zhipu v4 gateway call failed: %d %s", rec.Code, rec.Body.String())
	}
	if seenPath != "/api/paas/v4/chat/completions" {
		t.Fatalf("expected smart versioned path /api/paas/v4/chat/completions, got %q", seenPath)
	}

	// 3. Azure channel sends api-key header in addition to Bearer token
	azReq := httptest.NewRequest(http.MethodPost, "/api/v1/channels", bytes.NewBufferString(`{"name":"azure-prod","provider":"azure","protocol":"openai_chat","base_url":"`+mockUp.URL+`/openai/v1","api_key":"az-secret-key","groups":["enterprise"],"models":["gpt-5"],"status":"healthy","priority":10,"weight":100}`))
	azReq.AddCookie(adminCookie)
	srv.ServeHTTP(httptest.NewRecorder(), azReq)

	gwAz := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-5","messages":[{"role":"user","content":"hi"}]}`))
	gwAz.Header.Set("Authorization", "Bearer "+kOut.RawSecret)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, gwAz)
	if rec.Code != http.StatusOK || seenPath != "/openai/v1/chat/completions" || seenAPIKeyHeader != "az-secret-key" {
		t.Fatalf("azure routing failed: code=%d path=%q api-key=%q", rec.Code, seenPath, seenAPIKeyHeader)
	}
}
