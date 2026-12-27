package connect

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

type countingTransport struct{ calls atomic.Int32 }

func (t *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	t.calls.Add(1)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{"data":[{"id":"model"}]}`)),
	}, nil
}

func TestDiscoverEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if auth := r.Header.Get("Authorization"); auth != "" {
			t.Fatalf("discovery sent authorization header %q", auth)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"z"},{"id":"a"},{"id":"a"}]}`))
	}))
	defer srv.Close()

	addr := srv.Listener.Addr().(*net.TCPAddr)
	found := discoverEndpoints(context.Background(), []string{addr.IP.String()}, []int{addr.Port}, srv.Client())
	if len(found) != 1 {
		t.Fatalf("got %d endpoints, want 1", len(found))
	}
	wantURL := "http://" + net.JoinHostPort(addr.IP.String(), strconv.Itoa(addr.Port)) + "/v1"
	if found[0].BaseURL != wantURL {
		t.Fatalf("base URL = %q, want %q", found[0].BaseURL, wantURL)
	}
	if len(found[0].Models) != 2 || found[0].Models[0].ID != "a" || found[0].Models[1].ID != "z" {
		t.Fatalf("unexpected models: %+v", found[0].Models)
	}
}

func TestDiscoverEndpointsDoesNotProbePlaintextNonLoopback(t *testing.T) {
	transport := &countingTransport{}
	client := &http.Client{Transport: transport}
	if found := discoverEndpoints(context.Background(), []string{"192.0.2.10"}, []int{8000}, client); len(found) != 0 {
		t.Fatalf("found unsafe endpoints: %+v", found)
	}
	if transport.calls.Load() != 0 {
		t.Fatalf("plaintext non-loopback probe count = %d", transport.calls.Load())
	}
}

func TestProbeOpenAIModelsRejectsInvalidResponses(t *testing.T) {
	tests := map[string]http.Handler{
		"empty models": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"data":[]}`))
		}),
		"invalid JSON": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`not json`))
		}),
		"server error": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "no", http.StatusInternalServerError)
		}),
	}

	for name, handler := range tests {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			if models, ok := probeOpenAIModels(context.Background(), srv.Client(), srv.URL+"/v1"); ok {
				t.Fatalf("probe accepted models: %+v", models)
			}
		})
	}
}

func TestDiscoveryClientDoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		_, _ = w.Write([]byte(`{"data":[{"id":"model"}]}`))
	}))
	defer target.Close()
	srv := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer srv.Close()

	if models, ok := probeOpenAIModels(context.Background(), discoveryHTTPClient(), srv.URL+"/v1"); ok {
		t.Fatalf("probe followed redirect and returned %+v", models)
	}
	if redirected.Load() {
		t.Fatal("redirect target was requested")
	}
}
