package connect

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"forge/internal/config"
)

const (
	discoveryWorkers      = 64
	maxDiscoverySubnets   = 4
	maxDiscoveryBodyBytes = 1 << 20
	maxDiscoveredModels   = 1000
)

var discoveryPorts = []int{11434, 1234, 8000, 8080}

type DiscoveredEndpoint struct {
	BaseURL string
	Models  []ModelInfo
}

func (m *Manager) DiscoverLocal(ctx context.Context) []DiscoveredEndpoint {
	return discoverEndpoints(ctx, localDiscoveryHosts(), discoveryPorts, discoveryHTTPClient())
}

func localDiscoveryHosts() []string {
	localHosts := make(map[string]struct{})
	subnets := make(map[[3]byte]struct{})

	interfaces, err := net.Interfaces()
	if err != nil {
		return []string{"127.0.0.1"}
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ip, _, err := net.ParseCIDR(addr.String())
			if err != nil {
				continue
			}
			ip = ip.To4()
			if ip == nil || !ip.IsPrivate() {
				continue
			}
			localHosts[ip.String()] = struct{}{}
			subnets[[3]byte{ip[0], ip[1], ip[2]}] = struct{}{}
		}
	}

	prefixes := make([][3]byte, 0, len(subnets))
	for prefix := range subnets {
		prefixes = append(prefixes, prefix)
	}
	sort.Slice(prefixes, func(i, j int) bool {
		for n := range 3 {
			if prefixes[i][n] != prefixes[j][n] {
				return prefixes[i][n] < prefixes[j][n]
			}
		}
		return false
	})
	if len(prefixes) > maxDiscoverySubnets {
		prefixes = prefixes[:maxDiscoverySubnets]
	}
	hosts := []string{"127.0.0.1"}
	for host := range localHosts {
		hosts = append(hosts, host)
	}
	sort.Strings(hosts[1:])
	seen := make(map[string]struct{}, len(hosts)+len(prefixes)*254)
	for _, host := range hosts {
		seen[host] = struct{}{}
	}
	for last := 1; last < 255; last++ {
		for _, prefix := range prefixes {
			host := net.IPv4(prefix[0], prefix[1], prefix[2], byte(last)).String()
			if _, exists := seen[host]; exists {
				continue
			}
			seen[host] = struct{}{}
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func discoveryHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialContext: (&net.Dialer{
			Timeout: 300 * time.Millisecond,
		}).DialContext,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   500 * time.Millisecond,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func discoverEndpoints(ctx context.Context, hosts []string, ports []int, client *http.Client) []DiscoveredEndpoint {
	type target struct {
		host string
		port int
	}

	jobs := make(chan target)
	results := make(chan DiscoveredEndpoint)
	workerCount := min(discoveryWorkers, len(hosts)*len(ports))
	if workerCount == 0 {
		return nil
	}

	var workers sync.WaitGroup
	workers.Add(workerCount)
	for range workerCount {
		go func() {
			defer workers.Done()
			for job := range jobs {
				baseURL := "http://" + net.JoinHostPort(job.host, strconv.Itoa(job.port)) + "/v1"
				if config.ValidateEndpointURL(baseURL, false) != nil {
					continue
				}
				models, ok := probeOpenAIModels(ctx, client, baseURL)
				if !ok {
					continue
				}
				select {
				case results <- DiscoveredEndpoint{BaseURL: baseURL, Models: models}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, host := range hosts {
			for _, port := range ports {
				select {
				case jobs <- target{host: host, port: port}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	go func() {
		workers.Wait()
		close(results)
	}()

	var found []DiscoveredEndpoint
	for result := range results {
		found = append(found, result)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].BaseURL < found[j].BaseURL })
	return found
}

func probeOpenAIModels(ctx context.Context, client *http.Client, baseURL string) ([]ModelInfo, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/models", nil)
	if err != nil {
		return nil, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, false
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDiscoveryBodyBytes+1))
	if err != nil || len(raw) > maxDiscoveryBodyBytes {
		return nil, false
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, false
	}

	models := make([]ModelInfo, 0, min(len(body.Data), maxDiscoveredModels))
	seen := make(map[string]struct{})
	for _, entry := range body.Data {
		id := strings.TrimSpace(entry.ID)
		if id == "" || len(id) > 512 {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		models = append(models, ModelInfo{ID: id, Name: id})
		if len(models) == maxDiscoveredModels {
			break
		}
	}
	if len(models) == 0 {
		return nil, false
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, true
}
