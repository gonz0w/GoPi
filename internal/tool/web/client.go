package web

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"forge/internal/ferr"
	"forge/internal/tool"
)

const (
	requestTimeout   = 15 * time.Second
	maxResponseBytes = 1 << 20
	maxOutputBytes   = 64 << 10
	maxRedirects     = 5
)

type dnsResolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

type requester struct {
	client            *http.Client
	resolver          dnsResolver
	allowTestHosts    bool
	responseByteLimit int
	outputByteLimit   int
}

func newRequester() *requester {
	resolver := net.DefaultResolver
	return &requester{
		client:            productionClient(resolver),
		resolver:          resolver,
		responseByteLimit: maxResponseBytes,
		outputByteLimit:   maxOutputBytes,
	}
}

func productionClient(resolver dnsResolver) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("invalid destination: %w", err)
			}
			addresses, err := resolvePublic(ctx, resolver, host, false)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, address := range addresses {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(address.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          20,
		MaxIdleConnsPerHost:   2,
		DisableCompression:    false,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (r *requester) get(ctx context.Context, target *url.URL, rt tool.Runtime) (string, *url.URL, error) {
	if r == nil {
		return "", nil, ferr.Tool("network", "web client is not configured")
	}
	client := r.requestClient()
	current := cloneURL(target)
	for redirects := 0; ; redirects++ {
		if err := r.validateURL(ctx, current, rt); err != nil {
			return "", nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current.String(), nil)
		if err != nil {
			return "", nil, ferr.Tool("url", err.Error())
		}
		req.Header.Set("Accept", "text/html, text/plain;q=0.9, application/xhtml+xml;q=0.8")
		req.Header.Set("User-Agent", "GoPi-WebResearch/1.0")
		resp, err := client.Do(req)
		if err != nil {
			return "", nil, ferr.Tool("network", err.Error())
		}

		if isRedirect(resp.StatusCode) {
			resp.Body.Close()
			if redirects >= maxRedirects {
				return "", nil, ferr.Tool("redirect", "too many redirects")
			}
			location, err := resp.Location()
			if err != nil {
				return "", nil, ferr.Tool("redirect", "invalid redirect location")
			}
			current = location
			continue
		}
		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			resp.Body.Close()
			return "", nil, ferr.Tool("http_status", "HTTP status "+strconv.Itoa(resp.StatusCode))
		}

		limit := r.responseByteLimit
		if limit <= 0 {
			limit = maxResponseBytes
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, int64(limit+1)))
		resp.Body.Close()
		if readErr != nil {
			return "", nil, ferr.Tool("read", readErr.Error())
		}
		inputClipped := len(body) > limit
		if inputClipped {
			body = body[:limit]
		}
		content := readableText(body, resp.Header.Get("Content-Type"), current)
		if content == "" {
			content = "No readable text returned."
		}
		if inputClipped {
			content += "\n\n[response clipped]"
		}
		return clipText(content, r.outputLimit()), current, nil
	}
}

func (r *requester) outputLimit() int {
	if r == nil || r.outputByteLimit <= 0 {
		return maxOutputBytes
	}
	return r.outputByteLimit
}

func (r *requester) requestClient() *http.Client {
	base := r.client
	if base == nil {
		base = productionClient(r.resolver)
	}
	client := *base
	if client.Timeout <= 0 || client.Timeout > requestTimeout {
		client.Timeout = requestTimeout
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &client
}

func (r *requester) validateURL(ctx context.Context, target *url.URL, rt tool.Runtime) error {
	if target == nil || !strings.EqualFold(target.Scheme, "https") {
		return ferr.Tool("url", "only HTTPS URLs are allowed")
	}
	if target.User != nil {
		return ferr.Tool("url", "URL credentials are not allowed")
	}
	host := normalizeHost(target.Hostname())
	if host == "" {
		return ferr.Tool("url", "URL host is required")
	}
	if !r.allowTestHosts {
		if host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return ferr.Tool("url", "localhost is not allowed")
		}
		if net.ParseIP(host) != nil {
			return ferr.Tool("url", "IP literal hosts are not allowed")
		}
	}
	if err := rt.AllowNetwork(host); err != nil {
		return err
	}
	if _, err := resolvePublic(ctx, r.resolver, host, r.allowTestHosts); err != nil {
		return ferr.Tool("dns", err.Error())
	}
	return nil
}

func resolvePublic(ctx context.Context, resolver dnsResolver, host string, allowTestHosts bool) ([]netip.Addr, error) {
	if address, err := netip.ParseAddr(host); err == nil {
		if !allowTestHosts {
			return nil, fmt.Errorf("IP literal hosts are not allowed")
		}
		return []netip.Addr{address.Unmap()}, nil
	}
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	addresses, err := resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", host, err)
	}
	if len(addresses) == 0 {
		return nil, fmt.Errorf("resolve %s: no addresses", host)
	}
	for _, address := range addresses {
		address = address.Unmap()
		if !allowTestHosts && !isPublic(address) {
			return nil, fmt.Errorf("host %s resolves to a non-public address", host)
		}
	}
	return addresses, nil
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

func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
}

func cloneURL(target *url.URL) *url.URL {
	if target == nil {
		return nil
	}
	clone := *target
	return &clone
}
