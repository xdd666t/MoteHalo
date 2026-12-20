package release

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
)

type githubReleaseAsset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type githubReleaseResponse struct {
	ID        int64                `json:"id"`
	TagName   string               `json:"tag_name"`
	Draft     bool                 `json:"draft"`
	HTMLURL   string               `json:"html_url"`
	UploadURL string               `json:"upload_url"`
	Assets    []githubReleaseAsset `json:"assets"`
}

func newGitHubHTTPClients() (apiClient *http.Client, uploadClient *http.Client) {
	apiClient = &http.Client{Timeout: 60 * time.Second}

	// 资产上传客户端强制使用 HTTP/1.1，禁用 HTTP/2 多路复用，规避 uploads.github.com 大文件流式上传时的 RST_STREAM / unexpected EOF。
	uploadTransport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		TLSNextProto:          make(map[string]func(string, *tls.Conn) http.RoundTripper),
		ResponseHeaderTimeout: 300 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	uploadClient = &http.Client{
		Transport: uploadTransport,
		Timeout:   15 * time.Minute,
	}
	return apiClient, uploadClient
}

func fetchGitHubReleaseAssets(client *http.Client, owner, repo string, releaseID int64, token string) ([]githubReleaseAsset, error) {
	reqURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/%d/assets?per_page=100", owner, repo, releaseID)
	var assets []githubReleaseAsset
	if err := doGitHubJSONRequest(client, http.MethodGet, reqURL, token, nil, &assets); err != nil {
		return nil, err
	}
	return assets, nil
}

func deleteGitHubReleaseAsset(client *http.Client, owner, repo string, assetID int64, token string) error {
	delURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/assets/%d", owner, repo, assetID)
	return doGitHubJSONRequest(client, http.MethodDelete, delURL, token, nil, nil)
}

// findGitHubReleaseByTag 查找指定 Tag 对应的 Release，同时兼容 Draft Release
// （GitHub REST API `/releases/tags/{tag}` 对草稿返回 404，因此失败时回退扫描最近 Release 列表）。
func findGitHubReleaseByTag(client *http.Client, owner, repo, token, tag string) (*githubReleaseResponse, bool) {
	byTagURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/tags/%s", owner, repo, url.PathEscape(tag))
	var existing githubReleaseResponse
	if err := doGitHubJSONRequest(client, http.MethodGet, byTagURL, token, nil, &existing); err == nil && existing.ID > 0 {
		return &existing, true
	}
	listURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases?per_page=30", owner, repo)
	var list []githubReleaseResponse
	if err := doGitHubJSONRequest(client, http.MethodGet, listURL, token, nil, &list); err == nil {
		for i := range list {
			if list[i].TagName == tag && list[i].ID > 0 {
				return &list[i], true
			}
		}
	}
	return nil, false
}

func upsertGitHubRelease(
	client *http.Client,
	owner, repo, token, tag, name, body, targetCommitish string,
	draft, prerelease bool,
) (*githubReleaseResponse, error) {
	return upsertGitHubReleaseEx(client, owner, repo, token, tag, name, body, targetCommitish, draft, prerelease, false)
}

func upsertGitHubReleaseEx(
	client *http.Client,
	owner, repo, token, tag, name, body, targetCommitish string,
	draft, prerelease, preservePublished bool,
) (*githubReleaseResponse, error) {
	if existing, ok := findGitHubReleaseByTag(client, owner, repo, token, tag); ok {
		effectiveDraft := draft
		if preservePublished && !existing.Draft {
			effectiveDraft = false
		}
		patchURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/%d", owner, repo, existing.ID)
		payload := map[string]any{
			"tag_name":   tag,
			"name":       name,
			"body":       body,
			"draft":      effectiveDraft,
			"prerelease": prerelease,
		}
		var updated githubReleaseResponse
		if err := doGitHubJSONRequest(client, http.MethodPatch, patchURL, token, payload, &updated); err != nil {
			return nil, err
		}
		return &updated, nil
	}

	createURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases", owner, repo)
	payload := buildCreateReleasePayload(tag, name, body, targetCommitish, draft, prerelease)
	var created githubReleaseResponse
	if err := doGitHubJSONRequest(client, http.MethodPost, createURL, token, payload, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func publishGitHubRelease(client *http.Client, owner, repo, token string, releaseID int64, prerelease bool) (*githubReleaseResponse, error) {
	patchURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/%d", owner, repo, releaseID)
	payload := map[string]any{
		"draft":      false,
		"prerelease": prerelease,
	}
	var updated githubReleaseResponse
	if err := doGitHubJSONRequest(client, http.MethodPatch, patchURL, token, payload, &updated); err != nil {
		return nil, err
	}
	return &updated, nil
}

func dispatchGitHubWorkflow(client *http.Client, owner, repo, token, workflowFile, ref string, inputs map[string]string) error {
	reqURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/actions/workflows/%s/dispatches", owner, repo, url.PathEscape(workflowFile))
	payload := map[string]any{
		"ref":    ref,
		"inputs": inputs,
	}
	return doGitHubJSONRequest(client, http.MethodPost, reqURL, token, payload, nil)
}

// buildCreateReleasePayload 构造创建 Release 的请求体；targetCommitish 非空时显式指定 tag 落点提交，
// 避免 GitHub 默认把新 tag 打在远端默认分支的旧 HEAD 上（封版提交尚未推送时 tag 与 version.properties 不一致，触发云端 Release 流水线版本校验失败）。
func buildCreateReleasePayload(tag, name, body, targetCommitish string, draft, prerelease bool) map[string]any {
	payload := map[string]any{
		"tag_name":   tag,
		"name":       name,
		"body":       body,
		"draft":      draft,
		"prerelease": prerelease,
	}
	if c := strings.TrimSpace(targetCommitish); c != "" {
		payload["target_commitish"] = c
	}
	return payload
}

func doGitHubJSONRequest(client *http.Client, method, reqURL, token string, payload any, out any) error {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, reqURL, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	if out != nil && len(respBytes) > 0 {
		return json.Unmarshal(respBytes, out)
	}
	return nil
}

func prepareExistingReleaseAsset(
	apiClient *http.Client,
	owner, repo string,
	releaseID int64,
	token, fileName string,
	expectedSize int64,
	overwriteExisting bool,
) bool {
	assets, listErr := fetchGitHubReleaseAssets(apiClient, owner, repo, releaseID, token)
	if listErr != nil {
		return false
	}
	for _, a := range assets {
		if a.Name != fileName {
			continue
		}
		if !overwriteExisting && a.Size == expectedSize {
			fmt.Print(i18n.T("cliRelease.release.assetExistsSkip", fileName, expectedSize))
			return true
		}
		_ = deleteGitHubReleaseAsset(apiClient, owner, repo, a.ID, token)
		time.Sleep(500 * time.Millisecond)
		return false
	}
	return false
}

func isReleaseAssetUploaded(apiClient *http.Client, owner, repo string, releaseID int64, token, fileName string, expectedSize int64) bool {
	freshAssets, aErr := fetchGitHubReleaseAssets(apiClient, owner, repo, releaseID, token)
	if aErr != nil {
		return false
	}
	for _, fa := range freshAssets {
		if fa.Name == fileName && fa.Size == expectedSize {
			fmt.Print(i18n.T("cliRelease.release.assetVerified", fileName, expectedSize))
			return true
		}
	}
	return false
}

func uploadGitHubReleaseAssetWithRetry(
	apiClient *http.Client,
	uploadClient *http.Client,
	owner, repo string,
	releaseID int64,
	uploadURLTemplate, token, filePath string,
	overwriteExisting bool,
) error {
	baseUploadURL := uploadURLTemplate
	if idx := strings.Index(baseUploadURL, "{"); idx > 0 {
		baseUploadURL = baseUploadURL[:idx]
	}
	fileName := filepath.Base(filePath)
	fullURL := fmt.Sprintf("%s?name=%s", baseUploadURL, url.QueryEscape(fileName))

	stat, err := os.Stat(filePath)
	if err != nil {
		return err
	}
	expectedSize := stat.Size()

	const maxAttempts = 4
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if prepareExistingReleaseAsset(apiClient, owner, repo, releaseID, token, fileName, expectedSize, overwriteExisting) {
			return nil
		}

		doErr := uploadReleaseAssetOnce(uploadClient, fullURL, token, filePath, expectedSize)
		if doErr == nil {
			return nil
		}
		if isReleaseAssetUploaded(apiClient, owner, repo, releaseID, token, fileName, expectedSize) {
			return nil
		}
		if attempt >= maxAttempts {
			return fmt.Errorf("%s: %w", i18n.T("cliRelease.release.uploadAssetFailed", fileName, maxAttempts), doErr)
		}
		backoff := time.Duration(1<<uint(attempt)) * time.Second
		fmt.Print(i18n.T("cliRelease.release.uploadRetry", fileName, doErr, backoff, attempt+1, maxAttempts))
		time.Sleep(backoff)
	}
	return nil
}

func uploadReleaseAssetOnce(uploadClient *http.Client, fullURL, token, filePath string, expectedSize int64) error {
	f, oErr := os.Open(filePath)
	if oErr != nil {
		return oErr
	}
	defer f.Close()
	req, rErr := http.NewRequest(http.MethodPost, fullURL, f)
	if rErr != nil {
		return rErr
	}
	req.ContentLength = expectedSize
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, doErr := uploadClient.Do(req)
	if doErr != nil {
		return doErr
	}
	respBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
}

func isReleaseManifestAsset(name string) bool {
	return name == "SHA256SUMS.txt" || name == "motehalo.rb" || (strings.HasPrefix(name, "update-") && strings.HasSuffix(name, ".json"))
}

// uploadGitHubReleaseAssetsConcurrent 并发上传二进制/安装包大文件，全部完成后再按安全顺序串行上传清单资产（SHA256SUMS.txt / motehalo.rb / update-*.json）。
func uploadGitHubReleaseAssetsConcurrent(
	apiClient *http.Client,
	uploadClient *http.Client,
	owner, repo string,
	releaseID int64,
	uploadURLTemplate, token string,
	assetPaths []string,
	overwriteExisting bool,
	maxConcurrency int,
) error {
	if maxConcurrency <= 0 {
		maxConcurrency = 4
	}
	var regular []string
	var manifests []string
	for _, p := range assetPaths {
		if isReleaseManifestAsset(filepath.Base(p)) {
			manifests = append(manifests, p)
		} else {
			regular = append(regular, p)
		}
	}

	if len(regular) > 0 {
		sem := make(chan struct{}, maxConcurrency)
		var (
			wg       sync.WaitGroup
			firstErr error
			errMu    sync.Mutex
		)
		for _, p := range regular {
			assetPath := p
			assetName := filepath.Base(assetPath)
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				fmt.Print(i18n.T("cliRelease.release.uploadConcurrent", assetName))
				if err := uploadGitHubReleaseAssetWithRetry(apiClient, uploadClient, owner, repo, releaseID, uploadURLTemplate, token, assetPath, overwriteExisting); err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
				}
			}()
		}
		wg.Wait()
		if firstErr != nil {
			return firstErr
		}
	}

	for _, assetPath := range manifests {
		assetName := filepath.Base(assetPath)
		fmt.Print(i18n.T("cliRelease.release.uploadManifest", assetName))
		if err := uploadGitHubReleaseAssetWithRetry(apiClient, uploadClient, owner, repo, releaseID, uploadURLTemplate, token, assetPath, true); err != nil {
			return err
		}
	}
	return nil
}
