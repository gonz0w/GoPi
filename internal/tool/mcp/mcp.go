package mcp

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"forge/internal/config"
	"forge/internal/ferr"
	"forge/internal/tool"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxScannedTools    = 200
	maxSchemaBytes     = 16 << 10
	maxDiscoveryBytes  = 64 << 10
	maxCallResultBytes = 64 << 10
	maxRedirects       = 10
)

type client struct {
	config   config.MCPToolsConfig
	resolver dnsResolver
}

func Register(registry *tool.Registry, cfg config.MCPToolsConfig) {
	c := &client{config: cfg, resolver: net.DefaultResolver}
	registry.RegisterEffect(discoverTool{client: c}, tool.EffectNetwork)
	registry.RegisterEffect(callTool{client: c}, tool.EffectDelegation)
}

type discoverTool struct{ client *client }

func (discoverTool) Name() string { return "mcp.discover" }
func (discoverTool) Description() string {
	return "List configured MCP servers or discover a small, filtered set of tools from one server. MCP servers connect only for this call."
}
func (t discoverTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Discover configured MCP capabilities on demand", map[string]any{
		"server": serverProperty(t.client.config.Servers, false),
		"query":  map[string]any{"type": "string", "description": "Optional case-insensitive tool name or description filter"},
		"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 20, "description": "Maximum matching tools to return"},
	}, nil)
}

func (t discoverTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Server string `json:"server"`
		Query  string `json:"query"`
		Limit  int    `json:"limit"`
	}](input)
	if err != nil {
		return fail(ferr.Tool("args", err.Error()))
	}
	in.Server = strings.TrimSpace(in.Server)
	if in.Server == "" {
		return encodeResult(map[string]any{"servers": serverSummaries(t.client.config.Servers)}, false)
	}
	limit := in.Limit
	if limit == 0 {
		limit = t.client.config.DiscoverLimit
	}
	if limit < 1 || limit > 20 {
		return fail(ferr.Tool("args", "limit must be between 1 and 20"))
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	var found []toolSummary
	err = t.client.withSession(ctx, rt, in.Server, func(ctx context.Context, session *mcpsdk.ClientSession) error {
		scanned, outputBytes := 0, 0
		seenCursors := map[string]bool{}
		params := &mcpsdk.ListToolsParams{}
		for {
			page, err := session.ListTools(ctx, params)
			if err != nil {
				return err
			}
			for _, remote := range page.Tools {
				scanned++
				haystack := strings.ToLower(remote.Name + " " + remote.Description)
				if query == "" || strings.Contains(haystack, query) {
					summary := summarizeTool(remote)
					raw, _ := json.Marshal(summary)
					if outputBytes+len(raw) > maxDiscoveryBytes && len(found) > 0 {
						return nil
					}
					found = append(found, summary)
					outputBytes += len(raw)
					if len(found) >= limit {
						return nil
					}
				}
				if scanned >= maxScannedTools {
					return nil
				}
			}
			if page.NextCursor == "" {
				return nil
			}
			if seenCursors[page.NextCursor] {
				return errors.New("MCP server repeated a tools cursor")
			}
			seenCursors[page.NextCursor] = true
			params.Cursor = page.NextCursor
		}
	})
	if err != nil {
		return fail(ferr.Tool("mcp", err.Error()))
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return encodeResult(map[string]any{"server": in.Server, "tools": found}, false)
}

type callTool struct{ client *client }

func (callTool) Name() string { return "mcp.call" }
func (callTool) Description() string {
	return "Call one named tool on a configured MCP server. Use mcp.discover first when the tool name or arguments are unknown."
}
func (t callTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Call an MCP tool on demand", map[string]any{
		"server":    serverProperty(t.client.config.Servers, true),
		"tool":      map[string]any{"type": "string", "description": "Exact MCP tool name"},
		"arguments": map[string]any{"type": "object", "description": "Arguments matching the discovered input schema", "additionalProperties": true},
	}, []string{"server", "tool"})
}

func (t callTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Server    string         `json:"server"`
		Tool      string         `json:"tool"`
		Arguments map[string]any `json:"arguments"`
	}](input)
	if err != nil {
		return fail(ferr.Tool("args", err.Error()))
	}
	in.Server = strings.TrimSpace(in.Server)
	in.Tool = strings.TrimSpace(in.Tool)
	if in.Server == "" || in.Tool == "" {
		return fail(ferr.Tool("args", "server and tool are required"))
	}
	if in.Arguments == nil {
		in.Arguments = map[string]any{}
	}
	var result *mcpsdk.CallToolResult
	err = t.client.withSession(ctx, rt, in.Server, func(ctx context.Context, session *mcpsdk.ClientSession) error {
		var callErr error
		result, callErr = session.CallTool(ctx, &mcpsdk.CallToolParams{Name: in.Tool, Arguments: in.Arguments})
		return callErr
	})
	if err != nil {
		return fail(ferr.Tool("mcp", err.Error()))
	}
	return encodeCallResult(in.Server, in.Tool, result)
}

func (c *client) withSession(ctx context.Context, rt tool.Runtime, serverName string, run func(context.Context, *mcpsdk.ClientSession) error) (err error) {
	server, ok := c.config.Servers[serverName]
	if !ok {
		return fmt.Errorf("unknown MCP server %q", serverName)
	}
	timeout, _ := time.ParseDuration(c.config.Timeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var transport mcpsdk.Transport
	var process tool.ExecProcess
	switch server.Transport {
	case "http":
		if err := config.ValidateEndpointURL(server.URL, len(server.Headers) > 0); err != nil {
			return fmt.Errorf("MCP server %q URL: %w", serverName, err)
		}
		target, _ := url.Parse(server.URL)
		httpClient, err := c.httpClient(ctx, rt, target, server.Headers)
		if err != nil {
			return err
		}
		defer httpClient.CloseIdleConnections()
		transport = &mcpsdk.StreamableClientTransport{Endpoint: server.URL, HTTPClient: httpClient, MaxRetries: -1}
	case "stdio":
		starter, ok := rt.(tool.ProcessRuntime)
		if !ok {
			return errors.New("runtime does not support stdio MCP servers")
		}
		workdir := server.WorkDir
		if workdir == "" {
			workdir = rt.Workspace()
		} else if !filepath.IsAbs(workdir) {
			workdir = filepath.Join(rt.Workspace(), workdir)
		}
		if err := rt.AllowPath(workdir, "read"); err != nil {
			return err
		}
		process, err = starter.Start(ctx, server.Command, tool.ExecOpts{WorkDir: workdir, Timeout: timeout, Env: server.Env})
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, process.Close()) }()
		transport = &mcpsdk.IOTransport{Reader: process.Stdout(), Writer: process.Stdin()}
	default:
		return fmt.Errorf("unsupported MCP transport %q", server.Transport)
	}

	sdkClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "forge", Version: "1"}, nil)
	session, err := sdkClient.Connect(ctx, transport, nil)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, session.Close()) }()
	return run(ctx, session)
}

type dnsResolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

type pinnedDialer struct {
	resolver dnsResolver
	dial     func(context.Context, string, string) (net.Conn, error)
	mu       sync.RWMutex
	approved map[string][]netip.Addr
}

func (c *client) httpClient(ctx context.Context, rt tool.Runtime, target *url.URL, headers map[string]string) (*http.Client, error) {
	resolver := c.resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	netDialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	pins := &pinnedDialer{
		resolver: resolver,
		dial:     netDialer.DialContext,
		approved: make(map[string][]netip.Addr),
	}
	configuredLoopback := verifiedLoopbackHost(target.Hostname())
	if err := pins.approve(ctx, target, configuredLoopback, rt); err != nil {
		return nil, err
	}

	base := &http.Transport{
		DialContext:         pins.DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 5 * time.Second,
		IdleConnTimeout:     30 * time.Second,
		MaxIdleConns:        10,
		MaxIdleConnsPerHost: 2,
		ForceAttemptHTTP2:   true,
	}
	origin := urlOrigin(target)
	client := &http.Client{Transport: headerTransport{base: base, headers: headers, origin: origin}}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("too many redirects")
		}
		if err := config.ValidateEndpointURL(req.URL.String(), len(headers) > 0); err != nil {
			return err
		}
		if err := pins.approve(req.Context(), req.URL, configuredLoopback, rt); err != nil {
			return err
		}
		if urlOrigin(req.URL) != origin {
			for name := range headers {
				req.Header.Del(name)
			}
			req.Header.Del("Authorization")
			req.Header.Del("Proxy-Authorization")
			req.Header.Del("Cookie")
		}
		return nil
	}
	return client, nil
}

func (d *pinnedDialer) approve(ctx context.Context, target *url.URL, configuredLoopback bool, rt tool.Runtime) error {
	host := normalizeHost(target.Hostname())
	if host == "" {
		return errors.New("MCP URL host is required")
	}
	if err := rt.AllowNetwork(host); err != nil {
		return err
	}
	loopbackOnly := configuredLoopback && verifiedLoopbackHost(host)
	addresses, err := resolveApproved(ctx, d.resolver, host, loopbackOnly)
	if err != nil {
		return err
	}
	port, err := urlPort(target)
	if err != nil {
		return err
	}
	key := net.JoinHostPort(host, port)
	d.mu.Lock()
	d.approved[key] = addresses
	d.mu.Unlock()
	return nil
}

func (d *pinnedDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("invalid MCP destination: %w", err)
	}
	key := net.JoinHostPort(normalizeHost(host), port)
	d.mu.RLock()
	addresses := append([]netip.Addr(nil), d.approved[key]...)
	d.mu.RUnlock()
	if len(addresses) == 0 {
		return nil, fmt.Errorf("MCP destination %s was not approved", key)
	}
	var lastErr error
	for _, approved := range addresses {
		conn, err := d.dial(ctx, network, net.JoinHostPort(approved.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func resolveApproved(ctx context.Context, resolver dnsResolver, host string, loopbackOnly bool) ([]netip.Addr, error) {
	var addresses []netip.Addr
	if address, err := netip.ParseAddr(host); err == nil {
		addresses = []netip.Addr{address}
	} else {
		if resolver == nil {
			resolver = net.DefaultResolver
		}
		var err error
		addresses, err = resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, fmt.Errorf("resolve MCP host %s: %w", host, err)
		}
	}
	if len(addresses) == 0 {
		return nil, fmt.Errorf("resolve MCP host %s: no addresses", host)
	}
	approved := make([]netip.Addr, 0, len(addresses))
	seen := make(map[netip.Addr]bool)
	for _, address := range addresses {
		address = address.Unmap()
		if loopbackOnly {
			if !address.IsLoopback() {
				return nil, fmt.Errorf("MCP loopback host %s resolves to a non-loopback address", host)
			}
		} else if !isPublic(address) {
			return nil, fmt.Errorf("MCP host %s resolves to a non-public address", host)
		}
		if !seen[address] {
			approved = append(approved, address)
			seen[address] = true
		}
	}
	return approved, nil
}

func verifiedLoopbackHost(host string) bool {
	host = normalizeHost(host)
	if host == "localhost" {
		return true
	}
	address, err := netip.ParseAddr(host)
	return err == nil && address.IsLoopback()
}

func isPublic(address netip.Addr) bool {
	address = address.Unmap()
	if !address.IsValid() || !address.IsGlobalUnicast() || address.IsPrivate() ||
		address.IsLoopback() || address.IsLinkLocalUnicast() ||
		address.IsLinkLocalMulticast() || address.IsUnspecified() {
		return false
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("2001:10::/28"),
	netip.MustParsePrefix("2001:20::/28"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("fec0::/10"),
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
}

func urlPort(target *url.URL) (string, error) {
	if port := target.Port(); port != "" {
		return port, nil
	}
	switch strings.ToLower(target.Scheme) {
	case "http":
		return "80", nil
	case "https":
		return "443", nil
	default:
		return "", fmt.Errorf("unsupported MCP URL scheme %q", target.Scheme)
	}
}

func urlOrigin(target *url.URL) string {
	return strings.ToLower(target.Scheme) + "://" + strings.ToLower(target.Host)
}

type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
	origin  string
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header = req.Header.Clone()
	if urlOrigin(clone.URL) == t.origin {
		for name, value := range t.headers {
			clone.Header.Set(name, value)
		}
	}
	return t.base.RoundTrip(clone)
}

func encodeCallResult(server, toolName string, result *mcpsdk.CallToolResult) (tool.Result, error) {
	payload := map[string]any{
		"server": server, "tool": toolName, "is_error": result.IsError,
		"content": result.Content, "structured_content": result.StructuredContent,
	}
	budget := maxCallResultBytes
	if !consumeResultValue(reflect.ValueOf(payload), &budget, 0) {
		return oversizedCallResult()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fail(ferr.Tool("encode", err.Error()))
	}
	if len(raw) > maxCallResultBytes {
		return oversizedCallResult()
	}
	return tool.Result{Content: string(raw), Data: raw, IsError: result.IsError}, nil
}

func oversizedCallResult() (tool.Result, error) {
	return fail(ferr.Tool("mcp_result", fmt.Sprintf("MCP call result exceeds %d-byte limit", maxCallResultBytes)))
}

func consumeResultValue(value reflect.Value, budget *int, depth int) bool {
	if !value.IsValid() {
		return consumeBudget(budget, 4)
	}
	if depth > 100 || !consumeBudget(budget, 1) {
		return false
	}
	for value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return consumeBudget(budget, 4)
		}
		value = value.Elem()
		depth++
		if depth > 100 {
			return false
		}
	}
	switch value.Kind() {
	case reflect.String:
		return consumeBudget(budget, value.Len()+2)
	case reflect.Bool:
		return consumeBudget(budget, 5)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return consumeBudget(budget, 32)
	case reflect.Slice, reflect.Array:
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return consumeBudget(budget, value.Len())
		}
		for i := 0; i < value.Len(); i++ {
			if !consumeResultValue(value.Index(i), budget, depth+1) {
				return false
			}
		}
		return true
	case reflect.Map:
		if value.Type().Key().Kind() != reflect.String {
			return false
		}
		iterator := value.MapRange()
		for iterator.Next() {
			if !consumeBudget(budget, iterator.Key().Len()+2) || !consumeResultValue(iterator.Value(), budget, depth+1) {
				return false
			}
		}
		return true
	case reflect.Struct:
		typ := value.Type()
		for i := 0; i < value.NumField(); i++ {
			if typ.Field(i).PkgPath != "" {
				continue
			}
			if !consumeBudget(budget, len(typ.Field(i).Name)+2) || !consumeResultValue(value.Field(i), budget, depth+1) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func consumeBudget(budget *int, amount int) bool {
	if amount < 0 || amount > *budget {
		return false
	}
	*budget -= amount
	return true
}

type toolSummary struct {
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	InputSchema   any    `json:"input_schema,omitempty"`
	SchemaOmitted bool   `json:"schema_omitted,omitempty"`
}

func summarizeTool(remote *mcpsdk.Tool) toolSummary {
	summary := toolSummary{Name: clip(remote.Name, 256), Description: clip(remote.Description, 2000), InputSchema: remote.InputSchema}
	if raw, err := json.Marshal(remote.InputSchema); err != nil || len(raw) > maxSchemaBytes {
		summary.InputSchema = nil
		summary.SchemaOmitted = true
	}
	return summary
}

func clip(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func serverProperty(servers map[string]config.MCPServer, required bool) map[string]any {
	property := map[string]any{"type": "string", "description": "Configured MCP server name"}
	if required && len(servers) > 0 {
		names := make([]string, 0, len(servers))
		for name := range servers {
			names = append(names, name)
		}
		sort.Strings(names)
		property["enum"] = names
	}
	return property
}

func serverSummaries(servers map[string]config.MCPServer) []map[string]string {
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]map[string]string, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]string{"name": name, "transport": servers[name].Transport})
	}
	return out
}

func encodeResult(value any, isError bool) (tool.Result, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return fail(ferr.Tool("encode", err.Error()))
	}
	return tool.Result{Content: string(raw), Data: raw, IsError: isError}, nil
}

func fail(err error) (tool.Result, error) {
	return tool.Result{Content: err.Error(), IsError: true}, err
}
