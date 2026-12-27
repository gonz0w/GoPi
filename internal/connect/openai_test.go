package connect

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestListModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a"},{"id":"b"}]}`))
	}))
	defer srv.Close()
	ms, err := (OpenAI{}).ListModels(context.Background(), Endpoint{BaseURL: srv.URL + "/v1"})
	if err != nil || len(ms) != 2 || ms[0].ID != "a" {
		t.Fatalf("%v %+v", err, ms)
	}
}

func TestOpenAIEndpointNeverSendsCredentialsOverPlaintext(t *testing.T) {
	for _, endpoint := range []Endpoint{
		{BaseURL: "http://example.com/v1"},
		{BaseURL: "http://127.0.0.1:8000/v1", APIKey: "secret"},
		{BaseURL: "http://127.0.0.1:8000/v1", Headers: map[string]string{"Authorization": "secret"}},
	} {
		if _, err := (OpenAI{}).Open(endpoint, "test", "model"); err == nil {
			t.Fatalf("unsafe endpoint accepted: %+v", endpoint)
		}
	}
	if _, err := (OpenAI{}).Open(Endpoint{BaseURL: "http://127.0.0.1:8000/v1", APIKey: "none"}, "test", "model"); err != nil {
		t.Fatalf("credential-free loopback rejected: %v", err)
	}
}

func TestListModelsRedirectStripsCrossOriginHeaders(t *testing.T) {
	var received http.Header
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
		_, _ = w.Write([]byte(`{"data":[{"id":"redirected"}]}`))
	}))
	defer target.Close()
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/models", http.StatusFound)
	}))
	defer origin.Close()

	originalTransport := http.DefaultTransport
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // Test server certificates.
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	models, err := (OpenAI{}).ListModels(context.Background(), Endpoint{
		BaseURL: origin.URL + "/v1",
		APIKey:  "api-secret",
		Headers: map[string]string{"X-Credential": "configured-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "redirected" {
		t.Fatalf("models = %+v", models)
	}
	for _, name := range []string{"Authorization", "X-Credential"} {
		if value := received.Get(name); value != "" {
			t.Fatalf("cross-origin %s = %q", name, value)
		}
	}
}

func TestListModelsRedirectRejectsDowngrade(t *testing.T) {
	var reached atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached.Store(true)
	}))
	defer target.Close()
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/models", http.StatusFound)
	}))
	defer origin.Close()

	originalTransport := http.DefaultTransport
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // Test server certificate.
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	_, err := (OpenAI{}).ListModels(context.Background(), Endpoint{BaseURL: origin.URL + "/v1"})
	if err == nil || !strings.Contains(err.Error(), "cannot downgrade") {
		t.Fatalf("downgrade error = %v", err)
	}
	if reached.Load() {
		t.Fatal("downgrade target was reached")
	}
}

func TestStoreRoundTrip(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := Connection{ID: "openai", Provider: "openai", Auth: "api_key", BaseURL: "http://x", Model: "m"}
	if err := s.Save(c, "secret"); err != nil {
		t.Fatal(err)
	}
	got, key, ok := s.Active()
	if !ok || got.Model != "m" || key != "secret" {
		t.Fatalf("%v %+v %q", ok, got, key)
	}
}
