package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"forge/internal/config"
	"forge/internal/execution"
	"forge/internal/sandbox"
	"forge/internal/tool"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type echoInput struct {
	Text string `json:"text" jsonschema:"text to echo"`
}

type echoOutput struct {
	Text string `json:"text"`
}

func echoServer(toolCount int) *mcpsdk.Server {
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "echo", Description: "Echo supplied text"}, func(_ context.Context, _ *mcpsdk.CallToolRequest, in echoInput) (*mcpsdk.CallToolResult, echoOutput, error) {
		return nil, echoOutput{Text: in.Text}, nil
	})
	for i := 1; i < toolCount; i++ {
		name := "extra-" + string(rune('a'+i))
		mcpsdk.AddTool(server, &mcpsdk.Tool{Name: name, Description: "Extra test tool"}, func(_ context.Context, _ *mcpsdk.CallToolRequest, in echoInput) (*mcpsdk.CallToolResult, echoOutput, error) {
			return nil, echoOutput{Text: in.Text}, nil
		})
	}
	return server
}

type testRuntime struct {
	workspace string
	starter   execution.Starter
	network   []string
	starts    int
}

type staticResolver map[string][]netip.Addr

func (r staticResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	addresses, ok := r[host]
	if !ok {
		return nil, errors.New("not found")
	}
	return addresses, nil
}

type sequenceResolver struct {
	answers [][]netip.Addr
	calls   int
}

func (r *sequenceResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	answer := r.answers[r.calls]
	r.calls++
	return answer, nil
}

func (r *testRuntime) Workspace() string { return r.workspace }
func (r *testRuntime) Run(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
	return tool.ExecResult{}, nil
}
func (r *testRuntime) Start(ctx context.Context, command []string, opts tool.ExecOpts) (tool.ExecProcess, error) {
	r.starts++
	return r.starter.Start(ctx, command, opts)
}
func (*testRuntime) AllowPath(string, string) error { return nil }
func (*testRuntime) AllowCommand(string) error      { return nil }
func (r *testRuntime) AllowNetwork(host string) error {
	r.network = append(r.network, host)
	return nil
}
func (*testRuntime) Hook(context.Context, string, string) string { return "" }

func TestHTTPDiscoverAndCall(t *testing.T) {
	server := echoServer(6)
	baseHandler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return server }, &mcpsdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	httpServer := httptest.NewServer(baseHandler)
	defer httpServer.Close()

	cfg := config.MCPToolsConfig{
		DiscoverLimit: 3,
		Timeout:       "5s",
		Servers: map[string]config.MCPServer{
			"remote": {Transport: "http", URL: httpServer.URL},
		},
	}
	registry := tool.NewRegistry()
	Register(registry, cfg)
	runtime := &testRuntime{workspace: t.TempDir()}

	discovered, err := registry.Execute(context.Background(), "mcp.discover", json.RawMessage(`{"server":"remote"}`), runtime)
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Tools []toolSummary `json:"tools"`
	}
	if err := json.Unmarshal(discovered.Data, &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Tools) != 3 {
		t.Fatalf("discovered %d tools, want bounded 3: %s", len(catalog.Tools), discovered.Content)
	}
	if len(runtime.network) == 0 || runtime.network[0] == "" {
		t.Fatalf("network checks = %v", runtime.network)
	}

	called, err := registry.Execute(context.Background(), "mcp.call", json.RawMessage(`{"server":"remote","tool":"echo","arguments":{"text":"hello"}}`), runtime)
	if err != nil {
		t.Fatal(err)
	}
	if called.IsError || !strings.Contains(called.Content, "hello") {
		t.Fatalf("call result = %+v", called)
	}
}

func TestHTTPLocalhostServerRemainsSupported(t *testing.T) {
	server := echoServer(1)
	handler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return server }, &mcpsdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()
	endpoint, _ := url.Parse(httpServer.URL)
	endpoint.Host = net.JoinHostPort("localhost", endpoint.Port())

	registry := tool.NewRegistry()
	Register(registry, config.MCPToolsConfig{DiscoverLimit: 1, Timeout: "5s", Servers: map[string]config.MCPServer{
		"local": {Transport: "http", URL: endpoint.String()},
	}})
	result, err := registry.Execute(context.Background(), "mcp.call", json.RawMessage(`{"server":"local","tool":"echo","arguments":{"text":"loopback"}}`), &testRuntime{})
	if err != nil || result.IsError || !strings.Contains(result.Content, "loopback") {
		t.Fatalf("local loopback MCP failed: result=%+v err=%v", result, err)
	}
}

func TestHTTPServerRejectsUnsafePlaintextBeforeNetworkUse(t *testing.T) {
	runtime := &testRuntime{workspace: t.TempDir()}
	for _, server := range []config.MCPServer{
		{Transport: "http", URL: "http://example.com/mcp"},
		{Transport: "http", URL: "http://127.0.0.1:8080/mcp", Headers: map[string]string{"Authorization": "Bearer secret"}},
	} {
		configured := &client{config: config.MCPToolsConfig{Timeout: "1s", Servers: map[string]config.MCPServer{"unsafe": server}}}
		err := configured.withSession(context.Background(), runtime, "unsafe", func(context.Context, *mcpsdk.ClientSession) error { return nil })
		if err == nil {
			t.Fatalf("unsafe server accepted: %+v", server)
		}
	}
	if len(runtime.network) != 0 {
		t.Fatalf("unsafe endpoint reached network policy: %v", runtime.network)
	}
}

func TestHTTPRejectsNonPublicDNSAnswers(t *testing.T) {
	resolver := staticResolver{
		"private.example":     {netip.MustParseAddr("10.0.0.4")},
		"loopback.example":    {netip.MustParseAddr("127.0.0.1")},
		"linklocal.example":   {netip.MustParseAddr("169.254.169.254")},
		"multicast.example":   {netip.MustParseAddr("224.0.0.1")},
		"unspecified.example": {netip.MustParseAddr("0.0.0.0")},
		"mixed.example":       {netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("10.0.0.4")},
	}
	for host := range resolver {
		t.Run(host, func(t *testing.T) {
			target, _ := url.Parse("https://" + host + "/mcp")
			configured := &client{resolver: resolver}
			_, err := configured.httpClient(context.Background(), &testRuntime{}, target, nil)
			if err == nil || !strings.Contains(err.Error(), "non-public") {
				t.Fatalf("expected non-public address rejection, got %v", err)
			}
		})
	}
}

func TestHTTPDialUsesPinnedDNSAnswer(t *testing.T) {
	resolver := &sequenceResolver{answers: [][]netip.Addr{
		{netip.MustParseAddr("93.184.216.34")},
		{netip.MustParseAddr("10.0.0.4")},
	}}
	var dialed string
	pins := &pinnedDialer{
		resolver: resolver,
		dial: func(_ context.Context, _, address string) (net.Conn, error) {
			dialed = address
			return nil, errors.New("test dial stopped")
		},
		approved: make(map[string][]netip.Addr),
	}
	target, _ := url.Parse("https://rebind.example/mcp")
	if err := pins.approve(context.Background(), target, false, &testRuntime{}); err != nil {
		t.Fatal(err)
	}
	_, _ = pins.DialContext(context.Background(), "tcp", "rebind.example:443")
	if resolver.calls != 1 {
		t.Fatalf("resolver called %d times; dial re-resolved hostname", resolver.calls)
	}
	if dialed != "93.184.216.34:443" {
		t.Fatalf("dialed %q, want pinned public address", dialed)
	}
}

func TestHTTPRedirectIsRevalidatedAndDropsOriginCredentials(t *testing.T) {
	resolver := staticResolver{
		"origin.example":  {netip.MustParseAddr("93.184.216.34")},
		"target.example":  {netip.MustParseAddr("93.184.216.35")},
		"private.example": {netip.MustParseAddr("10.0.0.4")},
	}
	runtime := &testRuntime{}
	origin, _ := url.Parse("https://origin.example/mcp")
	httpClient, err := (&client{resolver: resolver}).httpClient(context.Background(), runtime, origin, map[string]string{
		"Authorization": "Bearer secret",
		"X-API-Key":     "secret",
	})
	if err != nil {
		t.Fatal(err)
	}

	privateRequest, _ := http.NewRequest(http.MethodGet, "https://private.example/mcp", nil)
	if err := httpClient.CheckRedirect(privateRequest, []*http.Request{{URL: origin}}); err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("expected private redirect rejection, got %v", err)
	}

	targetRequest, _ := http.NewRequest(http.MethodGet, "https://target.example/mcp", nil)
	targetRequest.Header.Set("Authorization", "Bearer secret")
	targetRequest.Header.Set("X-API-Key", "secret")
	if err := httpClient.CheckRedirect(targetRequest, []*http.Request{{URL: origin}}); err != nil {
		t.Fatal(err)
	}
	if targetRequest.Header.Get("Authorization") != "" || targetRequest.Header.Get("X-API-Key") != "" {
		t.Fatalf("origin credentials survived redirect: %v", targetRequest.Header)
	}
}

func TestPublicHTTPServerCannotRedirectToLoopback(t *testing.T) {
	resolver := staticResolver{
		"origin.example": {netip.MustParseAddr("93.184.216.34")},
		"localhost":      {netip.MustParseAddr("127.0.0.1")},
	}
	origin, _ := url.Parse("https://origin.example/mcp")
	httpClient, err := (&client{resolver: resolver}).httpClient(context.Background(), &testRuntime{}, origin, nil)
	if err != nil {
		t.Fatal(err)
	}
	redirect, _ := http.NewRequest(http.MethodGet, "https://localhost/mcp", nil)
	if err := httpClient.CheckRedirect(redirect, []*http.Request{{URL: origin}}); err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("expected loopback redirect rejection, got %v", err)
	}
}

func TestDiscoverListsServersWithoutConnecting(t *testing.T) {
	registry := tool.NewRegistry()
	Register(registry, config.MCPToolsConfig{DiscoverLimit: 8, Timeout: "1s", Servers: map[string]config.MCPServer{
		"z-local": {Transport: "stdio", Command: []string{"never"}},
		"a-http":  {Transport: "http", URL: "https://example.com/mcp"},
	}})
	runtime := &testRuntime{workspace: t.TempDir()}
	result, err := registry.Execute(context.Background(), "mcp.discover", nil, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.starts != 0 || len(runtime.network) != 0 {
		t.Fatalf("discovery connected: starts=%d network=%v", runtime.starts, runtime.network)
	}
	if !strings.Contains(result.Content, "a-http") || !strings.Contains(result.Content, "z-local") {
		t.Fatalf("server list = %s", result.Content)
	}
}

func TestStdioCallStartsProcessOnlyOnDemand(t *testing.T) {
	workspace := t.TempDir()
	box := sandbox.NewLocal("test", workspace)
	runner := execution.NewSandbox(box, execution.SandboxLimits{Workspace: workspace, DefaultTimeout: 5 * time.Second, MaxOutputBytes: 4096})
	runtime := &testRuntime{workspace: workspace, starter: runner}
	registry := tool.NewRegistry()
	Register(registry, config.MCPToolsConfig{DiscoverLimit: 4, Timeout: "5s", Servers: map[string]config.MCPServer{
		"local": {
			Transport: "stdio",
			Command:   []string{os.Args[0], "-test.run=^TestMCPStdioHelper$"},
			Env:       map[string]string{"GO_WANT_MCP_HELPER": "1"},
		},
	}})
	if runtime.starts != 0 {
		t.Fatal("stdio server started during registration")
	}
	result, err := registry.Execute(context.Background(), "mcp.call", json.RawMessage(`{"server":"local","tool":"echo","arguments":{"text":"stdio"}}`), runtime)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.starts != 1 || !strings.Contains(result.Content, "stdio") {
		t.Fatalf("starts=%d result=%s", runtime.starts, result.Content)
	}
}

func TestCallRejectsOversizedResult(t *testing.T) {
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "large"}, func(context.Context, *mcpsdk.CallToolRequest, struct{}) (*mcpsdk.CallToolResult, echoOutput, error) {
		return nil, echoOutput{Text: strings.Repeat("x", maxCallResultBytes+1)}, nil
	})
	handler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return server }, &mcpsdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()

	registry := tool.NewRegistry()
	Register(registry, config.MCPToolsConfig{DiscoverLimit: 4, Timeout: "5s", Servers: map[string]config.MCPServer{
		"local": {Transport: "http", URL: httpServer.URL},
	}})
	result, err := registry.Execute(context.Background(), "mcp.call", json.RawMessage(`{"server":"local","tool":"large"}`), &testRuntime{})
	if err == nil || !result.IsError || !strings.Contains(result.Content, "65536-byte limit") {
		t.Fatalf("expected bounded result rejection, result=%+v err=%v", result, err)
	}
	if len(result.Content) >= maxCallResultBytes {
		t.Fatalf("oversized result was emitted: %d bytes", len(result.Content))
	}
}

func TestMCPStdioHelper(t *testing.T) {
	if os.Getenv("GO_WANT_MCP_HELPER") != "1" {
		return
	}
	server := echoServer(1)
	if err := server.Run(context.Background(), &mcpsdk.StdioTransport{}); err != nil && err != io.EOF {
		os.Exit(2)
	}
	os.Exit(0)
}
