package grok

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	grokNPMRegistryURL         = "https://registry.npmjs.org/@xai-official/grok/latest"
	grokVersionRefreshInterval = 3 * time.Hour
	grokVersionFetchTimeout    = 10 * time.Second
	grokVersionMaxBody         = 1 << 20
)

var grokVersionFloor = [3]int{1, 0, 13}

type clientVersionCache struct {
	mu         sync.Mutex
	version    string
	checkedAt  time.Time
	refreshing bool
}

func acceptableGrokVersion(raw string) bool {
	v := strings.TrimSpace(raw)
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	var nums [3]int
	for i, part := range parts {
		if part == "" {
			return false
		}
		for j := 0; j < len(part); j++ {
			if part[j] < '0' || part[j] > '9' {
				return false
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return false
		}
		nums[i] = n
	}
	for i := 0; i < 3; i++ {
		if nums[i] > grokVersionFloor[i] {
			return true
		}
		if nums[i] < grokVersionFloor[i] {
			return false
		}
	}
	return true
}

func (c *clientVersionCache) current() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if acceptableGrokVersion(c.version) {
		return c.version
	}
	return defaultGrokClientVersion
}

func (c *clientVersionCache) begin(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refreshing {
		return false
	}
	if !c.checkedAt.IsZero() && now.Sub(c.checkedAt) < grokVersionRefreshInterval {
		return false
	}
	c.refreshing = true
	c.checkedAt = now
	return true
}

func (c *clientVersionCache) finish(ver string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if acceptableGrokVersion(ver) {
		c.version = strings.TrimSpace(ver)
	}
	c.refreshing = false
}

func fetchGrokLatestVersion(ctx context.Context, client *http.Client, endpoint string) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, grokVersionFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MoteHalo-Grok-VersionCheck")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &httpStatusErr{status: resp.StatusCode, msg: "registry non-2xx"}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, grokVersionMaxBody))
	if err != nil {
		return "", err
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", err
	}
	ver := strings.TrimSpace(payload.Version)
	if !acceptableGrokVersion(ver) {
		return "", &httpStatusErr{status: resp.StatusCode, msg: "invalid version"}
	}
	return ver, nil
}

func (p *Plugin) resolvedClientVersion() string {
	cur := p.verCache.current()
	endpoint := strings.TrimSpace(p.VersionRegistryURL)
	if endpoint == "" {
		// 仅在默认官方地址下才发起后台公开注册表检查，避免离线/测试环境访问公网
		if p.billingBase() != defaultBillingBaseURL {
			return cur
		}
		endpoint = grokNPMRegistryURL
	}
	if p.verCache.begin(time.Now()) {
		client := p.httpClient(context.Background())
		go func() {
			ver, err := fetchGrokLatestVersion(context.Background(), client, endpoint)
			if err != nil {
				p.verCache.finish("")
				return
			}
			p.verCache.finish(ver)
		}()
	}
	return cur
}
