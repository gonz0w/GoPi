package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"forge/internal/ferr"
	"forge/internal/tool"
)

type testRuntime struct {
	denied map[string]error
	hosts  []string
}

func (testRuntime) Workspace() string { return "." }
func (testRuntime) Run(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
	return tool.ExecResult{}, nil
}
func (testRuntime) AllowPath(string, string) error { return nil }
func (testRuntime) AllowCommand(string) error      { return nil }
func (r *testRuntime) AllowNetwork(host string) error {
	r.hosts = append(r.hosts, host)
	return r.denied[host]
}
func (testRuntime) Hook(context.Context, string, string) string { return "" }

type staticResolver map[string][]netip.Addr

func (r staticResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	addresses, ok := r[host]
	if !ok {
		return nil, errors.New("not found")
	}
	return addresses, nil
}

func tlsRequester(server *httptest.Server) *requester {
	return &requester{
		client:            server.Client(),
		resolver:          netResolverForTests{},
		allowTestHosts:    true,
		responseByteLimit: maxResponseBytes,
		outputByteLimit:   maxOutputBytes,
	}
}

type netResolverForTests struct{}

func (netResolverForTests) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
}

func TestFetchTLSReturnsReadableText(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><style>hidden</style></head><body><h1>Research</h1><p>Useful &amp; readable.</p><a href="/source">Source link</a></body></html>`))
	}))
	defer server.Close()

	runtime := &testRuntime{}
	result, err := (Fetch{requester: tlsRequester(server)}).Execute(context.Background(), json.RawMessage(`{"url":"`+server.URL+`/page"}`), runtime)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Content, "Research") || !strings.Contains(result.Content, "Useful & readable.") || !strings.Contains(result.Content, server.URL+"/source") || strings.Contains(result.Content, "hidden") {
		t.Fatalf("unexpected content: %q", result.Content)
	}
	if len(runtime.hosts) != 1 || runtime.hosts[0] != "127.0.0.1" {
		t.Fatalf("policy hosts = %v", runtime.hosts)
	}
}

func TestSearchTLSAddsQueryAndCleansLinks(t *testing.T) {
	var query string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<a href="https://duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fdocs">Example docs</a><script>bad()</script>`))
	}))
	defer server.Close()

	result, err := (Search{requester: tlsRequester(server), endpoint: server.URL + "/html/"}).Execute(
		context.Background(), json.RawMessage(`{"query":"secure research"}`), &testRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	if query != "secure research" || !strings.Contains(result.Content, "Example docs (https://example.com/docs)") || strings.Contains(result.Content, "bad()") {
		t.Fatalf("query=%q content=%q", query, result.Content)
	}
}

func TestRedirectIsRevalidatedByPolicy(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			target, _ := url.Parse(serverURLWithHost(r, "localhost", "/final"))
			http.Redirect(w, r, target.String(), http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("should not be fetched"))
	}))
	defer server.Close()

	denial := ferr.Policy("network", "localhost denied")
	runtime := &testRuntime{denied: map[string]error{"localhost": denial}}
	result, err := (Fetch{requester: tlsRequester(server)}).Execute(context.Background(), json.RawMessage(`{"url":"`+server.URL+`/start"}`), runtime)
	if err == nil || !result.IsError || !ferr.IsKind(err, ferr.KindPolicy) {
		t.Fatalf("expected redirect policy denial, result=%+v err=%v", result, err)
	}
	if len(runtime.hosts) != 2 || runtime.hosts[1] != "localhost" {
		t.Fatalf("policy hosts = %v", runtime.hosts)
	}
}

func serverURLWithHost(r *http.Request, host, path string) string {
	_, port, _ := strings.Cut(r.Host, ":")
	return "https://" + host + ":" + port + path
}

func TestProductionValidationRejectsUnsafeDestinations(t *testing.T) {
	resolver := staticResolver{
		"private.example":     {netip.MustParseAddr("10.0.0.4")},
		"link-local.example":  {netip.MustParseAddr("169.254.169.254")},
		"unspecified.example": {netip.MustParseAddr("0.0.0.0")},
		"mixed.example":       {netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("10.0.0.4")},
		"cgnat.example":       {netip.MustParseAddr("100.64.0.1")},
	}
	r := &requester{client: &http.Client{}, resolver: resolver}
	runtime := &testRuntime{}

	for _, rawURL := range []string{
		"http://example.com",
		"https://user:secret@example.com",
		"https://localhost/path",
		"https://127.0.0.1/path",
		"https://private.example/path",
		"https://link-local.example/path",
		"https://unspecified.example/path",
		"https://mixed.example/path",
		"https://cgnat.example/path",
	} {
		t.Run(rawURL, func(t *testing.T) {
			target, _ := url.Parse(rawURL)
			err := r.validateURL(context.Background(), target, runtime)
			if err == nil || !ferr.IsKind(err, ferr.KindTool) {
				t.Fatalf("expected unsafe destination rejection, got %v", err)
			}
		})
	}
}

func TestFetchRejectsNon2xxAndClipsResponses(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.Error(w, "missing", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(strings.Repeat("x", 100)))
	}))
	defer server.Close()
	r := tlsRequester(server)
	r.responseByteLimit = 20
	r.outputByteLimit = 200

	result, err := (Fetch{requester: r}).Execute(context.Background(), json.RawMessage(`{"url":"`+server.URL+`/missing"}`), &testRuntime{})
	if err == nil || !result.IsError {
		t.Fatalf("expected non-2xx failure, result=%+v err=%v", result, err)
	}
	result, err = (Fetch{requester: r}).Execute(context.Background(), json.RawMessage(`{"url":"`+server.URL+`/large"}`), &testRuntime{})
	if err != nil || !strings.Contains(result.Content, "[response clipped]") {
		t.Fatalf("expected clipped response, result=%+v err=%v", result, err)
	}
}
