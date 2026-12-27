package httpsecure

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestInitialRequestUsesConfiguredProxy(t *testing.T) {
	var targetReached atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetReached.Store(true)
		http.Error(w, "request bypassed proxy", http.StatusInternalServerError)
	}))
	defer target.Close()

	var proxyRequests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxyRequests.Add(1)
		_, _ = io.WriteString(w, "proxied")
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	client := &http.Client{}
	ConfigureRedirects(client, transport, origin, false, nil)

	resp, err := client.Get(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(body) != "proxied" || proxyRequests.Load() != 1 {
		t.Fatalf("body = %q, proxy requests = %d", body, proxyRequests.Load())
	}
	if targetReached.Load() {
		t.Fatal("initial request bypassed the configured proxy")
	}
}

func TestRedirectRejectsConfiguredProxyWhenPinningCannotBeGuaranteed(t *testing.T) {
	var targetReached atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		targetReached.Store(true)
	}))
	defer target.Close()
	targetURL, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer origin.Close()
	originURL, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatal(err)
	}

	var proxyReached atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		proxyReached.Store(true)
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = func(req *http.Request) (*url.URL, error) {
		if req.URL.Host == targetURL.Host {
			return proxyURL, nil
		}
		return nil, nil
	}
	client := &http.Client{}
	ConfigureRedirects(client, transport, originURL, false, nil)

	_, err = client.Get(origin.URL)
	if err == nil || !strings.Contains(err.Error(), "redirect through configured proxy rejected: DNS pinning cannot be guaranteed") {
		t.Fatalf("redirect error = %v", err)
	}
	if targetReached.Load() {
		t.Fatal("redirect target was reached")
	}
	if proxyReached.Load() {
		t.Fatal("redirect was sent through the configured proxy")
	}
}

func TestDirectRedirectUsesPinnedAddress(t *testing.T) {
	var targetReached atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetReached.Store(true)
		_, _ = io.WriteString(w, "redirected")
	}))
	defer target.Close()
	targetURL, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	targetURL.Host = net.JoinHostPort("localhost", targetURL.Port())

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetURL.String(), http.StatusFound)
	}))
	defer origin.Close()
	originURL, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var proxyRequests []string
	var dialed []string
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = func(req *http.Request) (*url.URL, error) {
		mu.Lock()
		proxyRequests = append(proxyRequests, req.URL.String())
		mu.Unlock()
		return nil, nil
	}
	dialer := &net.Dialer{}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		mu.Lock()
		dialed = append(dialed, address)
		mu.Unlock()
		return dialer.DialContext(ctx, network, address)
	}
	client := &http.Client{}
	ConfigureRedirects(client, transport, originURL, false, nil)

	resp, err := client.Get(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(body) != "redirected" || !targetReached.Load() {
		t.Fatalf("body = %q, target reached = %v", body, targetReached.Load())
	}

	mu.Lock()
	gotProxyRequests := append([]string(nil), proxyRequests...)
	gotDialed := append([]string(nil), dialed...)
	mu.Unlock()
	if len(gotProxyRequests) != 2 || gotProxyRequests[1] != targetURL.String() {
		t.Fatalf("proxy function requests = %v", gotProxyRequests)
	}
	var pinnedDial bool
	for _, address := range gotDialed {
		host, port, splitErr := net.SplitHostPort(address)
		if splitErr != nil || port != targetURL.Port() {
			continue
		}
		if net.ParseIP(host) == nil {
			t.Fatalf("redirect dial was not pinned to an IP address: %q", address)
		}
		pinnedDial = true
	}
	if !pinnedDial {
		t.Fatalf("no pinned redirect dial found in %v", gotDialed)
	}
}
