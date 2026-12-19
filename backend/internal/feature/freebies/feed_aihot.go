package freebies

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// FeedSyncResult 描述一次情报源刷新结果。
type FeedSyncResult struct {
	FeedID        string `json:"feedId"`
	FeedName      string `json:"feedName"`
	Status        string `json:"status"` // "updated" | "not_modified" | "skipped_cooldown" | "error"
	Total         int    `json:"total"`
	Added         int    `json:"added"`
	Changed       int    `json:"changed"`
	Removed       int    `json:"removed"`
	SourceUpdated string `json:"sourceUpdated,omitempty"`
	Message       string `json:"message"`
}

func (rt *Runtime) syncSingleFeed(ctx context.Context, feed FeedSource, force bool) FeedSyncResult {
	res := FeedSyncResult{FeedID: feed.ID, FeedName: feed.Name}
	if !feed.Enabled {
		res.Status = "skipped_cooldown"
		res.Message = "订阅源已停用"
		return res
	}
	parsedURL, err := url.Parse(strings.TrimSpace(feed.URL))
	if err != nil || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") || parsedURL.Host == "" {
		res.Status = "error"
		res.Message = "订阅地址无效"
		return res
	}

	nowMs := time.Now().UnixMilli()
	cooldownMs := int64(maxInt(feed.CooldownMin, 30)) * 60 * 1000
	if !force && feed.LastFetchedAt > 0 && nowMs-feed.LastFetchedAt < cooldownMs && feed.ItemCount > 0 {
		res.Status = "skipped_cooldown"
		res.Total = feed.ItemCount
		res.Message = fmt.Sprintf("处于 %d 分钟防刷冷却内，已复用本地缓存", maxInt(feed.CooldownMin, 30))
		return res
	}

	rawBytes, etag, lastMod, earlyRes, ok := rt.fetchFeedPayload(ctx, &feed, nowMs, res)
	if !ok {
		return earlyRes
	}
	sourceUpdated, items, parseErr := parseFeedPayload(feed, rawBytes)
	if parseErr != nil {
		feed.LastError = parseErr.Error()
		_, _ = rt.repo.upsertFeed(ctx, feed)
		res.Status = "error"
		res.Message = parseErr.Error()
		return res
	}

	added, changed, removed, err := rt.repo.replaceFeedOffers(ctx, feed.ID, items)
	if err != nil {
		res.Status = "error"
		res.Message = "保存情报快照失败: " + err.Error()
		return res
	}
	rt.recordFeedSyncSuccess(ctx, &feed, nowMs, etag, lastMod, sourceUpdated)

	res.Status = "updated"
	res.Total = len(items)
	res.Added = added
	res.Changed = changed
	res.Removed = removed
	res.SourceUpdated = feed.SourceUpdated
	res.Message = fmt.Sprintf("同步成功：共 %d 项（新增 %d · 变动 %d · 下架 %d）", len(items), added, changed, removed)
	return res
}

func (rt *Runtime) fetchFeedPayload(
	ctx context.Context,
	feed *FeedSource,
	nowMs int64,
	res FeedSyncResult,
) (rawBytes []byte, etag, lastMod string, earlyRes FeedSyncResult, ok bool) {
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, feed.URL, nil)
	if err != nil {
		res.Status = "error"
		res.Message = err.Error()
		return nil, "", "", res, false
	}
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("User-Agent", "MoteHalo-FreebiesRadar/1.0")
	if feed.ETag != "" {
		req.Header.Set("If-None-Match", feed.ETag)
	}
	if feed.LastModified != "" {
		req.Header.Set("If-Modified-Since", feed.LastModified)
	}

	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			res.Status = "cancelled"
			res.Message = "已终止"
			return nil, "", "", res, false
		}
		feed.LastError = err.Error()
		_, _ = rt.repo.upsertFeed(ctx, *feed)
		res.Status = "error"
		res.Message = "拉取失败: " + err.Error()
		return nil, "", "", res, false
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		feed.LastFetchedAt = nowMs
		feed.LastError = ""
		_, _ = rt.repo.upsertFeed(ctx, *feed)
		res.Status = "not_modified"
		res.Total = feed.ItemCount
		res.SourceUpdated = feed.SourceUpdated
		res.Message = "远端内容无变更（ETag 304 命中）"
		return nil, "", "", res, false
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests {
			msg = "触发源站限流 (HTTP 429)，请稍后再试"
		}
		feed.LastError = msg
		_, _ = rt.repo.upsertFeed(ctx, *feed)
		res.Status = "error"
		res.Message = msg
		return nil, "", "", res, false
	}

	body, readErr := readFeedHTTPBody(resp)
	if readErr != nil {
		res.Status = "error"
		res.Message = readErr.Error()
		return nil, "", "", res, false
	}
	return body, strings.TrimSpace(resp.Header.Get("ETag")), strings.TrimSpace(resp.Header.Get("Last-Modified")), res, true
}

func readFeedHTTPBody(resp *http.Response) ([]byte, error) {
	var reader io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("解压 gzip 响应失败: %w", err)
		}
		defer gz.Close()
		reader = gz
	}
	rawBytes, err := io.ReadAll(io.LimitReader(reader, 4*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}
	return rawBytes, nil
}

func parseFeedPayload(feed FeedSource, rawBytes []byte) (string, []OfferItem, error) {
	trimmed := strings.TrimSpace(string(rawBytes))
	if feed.Kind == "custom_json" || strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return ParseCustomJSONFeed(feed.ID, rawBytes)
	}
	updated, items := ParseAihotMarkdown(feed.ID, string(rawBytes))
	return updated, items, nil
}

func (rt *Runtime) recordFeedSyncSuccess(ctx context.Context, feed *FeedSource, nowMs int64, etag, lastMod, sourceUpdated string) {
	feed.LastFetchedAt = nowMs
	feed.LastError = ""
	if etag != "" {
		feed.ETag = etag
	}
	if lastMod != "" {
		feed.LastModified = lastMod
	}
	if sourceUpdated != "" {
		feed.SourceUpdated = sourceUpdated
	}
	_, _ = rt.repo.upsertFeed(ctx, *feed)
}
