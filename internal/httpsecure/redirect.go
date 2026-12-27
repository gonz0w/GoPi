package httpsecure

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"

	"forge/internal/config"
)

const maxRedirects = 10

type directRedirectContextKey struct{}

type redirectPolicy struct {
	origin            *url.URL
	originLoopback    bool
	credentialed      bool
	configuredHeaders map[string]string
	dial              func(context.Context, string, string) (net.Conn, error)
	proxy             func(*http.Request) (*url.URL, error)
	mu                sync.RWMutex
	approved          map[string][]netip.Addr
}

// ConfigureRedirects validates redirect destinations, pins their approved DNS
// answers for dialing, and prevents origin-bound headers from crossing origins.
func ConfigureRedirects(client *http.Client, transport *http.Transport, origin *url.URL, credentialed bool, configuredHeaders map[string]string) {
	dial := transport.DialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	policy := &redirectPolicy{
		origin:            origin,
		credentialed:      credentialed,
		configuredHeaders: configuredHeaders,
		dial:              dial,
		proxy:             transport.Proxy,
		approved:          make(map[string][]netip.Addr),
	}
	if origin != nil {
		policy.originLoopback = verifiedLoopbackHost(origin.Hostname())
	}
	transport.DialContext = policy.dialContext
	transport.Proxy = policy.proxyForRequest
	client.Transport = transport
	client.CheckRedirect = policy.checkRedirect
}

func (p *redirectPolicy) proxyForRequest(req *http.Request) (*url.URL, error) {
	if p.proxy == nil || req.Context().Value(directRedirectContextKey{}) == true {
		return nil, nil
	}
	return p.proxy(req)
}

func (p *redirectPolicy) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 {
		return errors.New("redirect has no originating request")
	}
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	previous := via[len(via)-1].URL
	if strings.EqualFold(previous.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
		return errors.New("HTTPS redirect cannot downgrade to HTTP")
	}

	sameOrigin := urlOrigin(req.URL) == urlOrigin(p.origin)
	if err := config.ValidateEndpointURL(req.URL.String(), p.credentialed && sameOrigin); err != nil {
		return fmt.Errorf("unsafe redirect destination: %w", err)
	}
	addresses, err := validateRedirectHost(req.Context(), req.URL.Hostname(), p.originLoopback)
	if err != nil {
		return err
	}
	port, err := urlPort(req.URL)
	if err != nil {
		return err
	}
	if p.proxy != nil {
		proxyURL, err := p.proxy(req)
		if err != nil {
			return fmt.Errorf("evaluate proxy for redirect: %w", err)
		}
		if proxyURL != nil {
			return errors.New("redirect through configured proxy rejected: DNS pinning cannot be guaranteed")
		}
		*req = *req.WithContext(context.WithValue(req.Context(), directRedirectContextKey{}, true))
	}
	key := net.JoinHostPort(normalizeHost(req.URL.Hostname()), port)
	p.mu.Lock()
	p.approved[key] = addresses
	p.mu.Unlock()
	if !sameOrigin {
		stripCrossOriginHeaders(req.Header, p.configuredHeaders)
	}
	return nil
}

func (p *redirectPolicy) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	key := net.JoinHostPort(normalizeHost(host), port)
	p.mu.RLock()
	addresses := append([]netip.Addr(nil), p.approved[key]...)
	p.mu.RUnlock()
	if len(addresses) == 0 {
		return p.dial(ctx, network, address)
	}
	var lastErr error
	for _, approved := range addresses {
		conn, err := p.dial(ctx, network, net.JoinHostPort(approved.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func validateRedirectHost(ctx context.Context, host string, originLoopback bool) ([]netip.Addr, error) {
	host = normalizeHost(host)
	if host == "" {
		return nil, errors.New("redirect destination host is required")
	}
	addresses, err := resolve(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve redirect host %s: %w", host, err)
	}
	loopbackOnly := originLoopback && verifiedLoopbackHost(host)
	approved := make([]netip.Addr, 0, len(addresses))
	seen := make(map[netip.Addr]bool)
	for _, address := range addresses {
		address = address.Unmap()
		if loopbackOnly {
			if !address.IsLoopback() {
				return nil, fmt.Errorf("redirect loopback host %s resolves to a non-loopback address", host)
			}
		} else if !isPublic(address) {
			return nil, fmt.Errorf("redirect host %s resolves to a non-public address", host)
		}
		if !seen[address] {
			approved = append(approved, address)
			seen[address] = true
		}
	}
	return approved, nil
}

func resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if address, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{address}, nil
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 {
		return nil, errors.New("no addresses")
	}
	return addresses, nil
}

func stripCrossOriginHeaders(headers http.Header, configured map[string]string) {
	for name := range configured {
		headers.Del(name)
	}
	for name := range headers {
		switch http.CanonicalHeaderKey(name) {
		case "Accept", "Accept-Encoding", "Content-Length", "Content-Type", "User-Agent":
		default:
			headers.Del(name)
		}
	}
	headers.Del("Authorization")
	headers.Del("Proxy-Authorization")
	headers.Del("Cookie")
}

func urlOrigin(target *url.URL) string {
	if target == nil {
		return ""
	}
	port := target.Port()
	if port == "" {
		switch strings.ToLower(target.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return strings.ToLower(target.Scheme) + "://" + normalizeHost(target.Hostname()) + ":" + port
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
		return "", fmt.Errorf("unsupported redirect URL scheme %q", target.Scheme)
	}
}

func verifiedLoopbackHost(host string) bool {
	host = normalizeHost(host)
	if host == "localhost" {
		return true
	}
	address, err := netip.ParseAddr(host)
	return err == nil && address.IsLoopback()
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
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
