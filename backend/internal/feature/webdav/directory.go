package webdav

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"motehalo/backend/internal/core/i18n"
)

var ancestorsNotFoundRe = regexp.MustCompile(`(?i)ancestors?[-_\s]?not[-_\s]?found`)

func probeRemoteDirectory(ctx context.Context, client *transportClient, user, pass, dirURL string) (httpResponseData, error) {
	return client.send(ctx, user, pass, httpRequestSpec{
		URL:    dirURL,
		Method: "PROPFIND",
		Headers: map[string]string{
			"Depth":        "0",
			"Content-Type": "application/xml; charset=utf-8",
		},
		Body: []byte(propfindExistsBody),
	})
}

func verifyCollectionExistsOn405(ctx context.Context, client *transportClient, user, pass, dirURL string, mkcolResp httpResponseData) bool {
	if ancestorsNotFoundRe.Match(mkcolResp.BodyBytes) {
		return false
	}
	checkResp, err := probeRemoteDirectory(ctx, client, user, pass, dirURL)
	if err != nil {
		return false
	}
	return checkResp.Status == 200 || checkResp.Status == 207
}

func createDirectorySegments(ctx context.Context, client *transportClient, user, pass, prefixURL string, segments []string) (failedIdx int, err error) {
	cur := strings.TrimRight(prefixURL, "/")
	for i, seg := range segments {
		cur += "/" + url.PathEscape(seg)
		dirURL := cur + "/"
		resp, reqErr := client.send(ctx, user, pass, httpRequestSpec{
			URL:    dirURL,
			Method: "MKCOL",
		})
		if reqErr != nil {
			return i, reqErr
		}
		if resp.Status == 200 || resp.Status == 201 || resp.Status == 204 {
			continue
		}
		if resp.Status == 405 && verifyCollectionExistsOn405(ctx, client, user, pass, dirURL, resp) {
			continue
		}
		return i, buildHTTPError(resp)
	}
	return -1, nil
}

func isFallbackableTopLevelFailure(failedIdx int, err error) bool {
	if failedIdx != 0 || err == nil {
		return false
	}
	reqErr, ok := err.(*WebdavRequestError)
	if !ok {
		return false
	}
	return reqErr.Status == 403 || reqErr.Status == 405 || reqErr.Status == 409
}

func tryCreateUnderRootCollections(ctx context.Context, client *transportClient, user, pass, baseURL, remoteDir string, rawSegments []string) string {
	rootListResp, err := client.send(ctx, user, pass, httpRequestSpec{
		URL:    baseURL + "/",
		Method: "PROPFIND",
		Headers: map[string]string{
			"Depth":        "1",
			"Content-Type": "application/xml; charset=utf-8",
		},
		Body: []byte(propfindListBody),
	})
	if err != nil || (!rootListResp.OK && rootListResp.Status != 207) {
		return ""
	}
	candidates := ParseChildCollectionNames(string(rootListResp.BodyBytes), baseURL+"/")
	encodedTail := encodeRemoteDirPath(remoteDir)

	for _, rootFolder := range candidates {
		if rootFolder == rawSegments[0] {
			continue
		}
		candidateDir := rootFolder + "/" + remoteDir
		candidatePrefixURL := baseURL + "/" + url.PathEscape(rootFolder)
		candidateFinalURL := candidatePrefixURL + "/" + encodedTail + "/"

		probe, pErr := probeRemoteDirectory(ctx, client, user, pass, candidateFinalURL)
		if pErr == nil && (probe.Status == 200 || probe.Status == 207) {
			return candidateDir
		}
		if pErr == nil && (probe.Status == 401 || probe.Status >= 500) {
			continue
		}
		if _, mkErr := createDirectorySegments(ctx, client, user, pass, candidatePrefixURL, rawSegments); mkErr == nil {
			return candidateDir
		}
	}
	return ""
}

// ensureRemoteDirectory 确认并按需逐段创建远端目录，支持坚果云根目录限制下的自动子集合回退。
func ensureRemoteDirectory(ctx context.Context, client *transportClient, user, pass, baseURL, rawRemoteDir string) (string, error) {
	cleanBase := strings.TrimRight(baseURL, "/")
	remoteDir, err := NormalizeRemoteDir(rawRemoteDir)
	if err != nil {
		return "", err
	}
	if remoteDir == "" {
		return "", nil
	}

	rawSegments := strings.Split(remoteDir, "/")
	finalDirURL := cleanBase + "/" + encodeRemoteDirPath(remoteDir) + "/"

	probe, err := probeRemoteDirectory(ctx, client, user, pass, finalDirURL)
	if err != nil {
		return "", err
	}
	if probe.Status == 200 || probe.Status == 207 {
		return remoteDir, nil
	}
	if probe.Status == 401 || probe.Status >= 500 {
		return "", buildHTTPError(probe)
	}

	failedIdx, mkErr := createDirectorySegments(ctx, client, user, pass, cleanBase, rawSegments)
	if mkErr == nil {
		return remoteDir, nil
	}
	if isFallbackableTopLevelFailure(failedIdx, mkErr) {
		if fallbackDir := tryCreateUnderRootCollections(ctx, client, user, pass, cleanBase, remoteDir, rawSegments); fallbackDir != "" {
			return fallbackDir, nil
		}
	}
	return "", mkErr
}

func verifyRootEndpoint(ctx context.Context, client *transportClient, user, pass, baseURL string, hasRemoteDir bool) error {
	rootResp, err := probeRemoteDirectory(ctx, client, user, pass, baseURL+"/")
	if err != nil {
		return err
	}
	if rootResp.Status == 401 || rootResp.Status >= 500 || (rootResp.Status == 403 && !hasRemoteDir) {
		return buildHTTPError(rootResp)
	}
	if rootResp.OK || rootResp.Status == 207 || rootResp.Status == 403 {
		return nil
	}
	optResp, optErr := client.send(ctx, user, pass, httpRequestSpec{
		URL:    baseURL + "/",
		Method: http.MethodOptions,
	})
	if optErr != nil {
		return optErr
	}
	if optResp.Status == 401 || optResp.Status == 403 || optResp.Status >= 500 {
		return buildHTTPError(optResp)
	}
	if !optResp.OK {
		return buildHTTPError(rootResp)
	}
	return nil
}

func formatConnectionSuccessMessage(rawDir, effectiveDir, targetDirURL string) string {
	if effectiveDir != rawDir {
		return i18n.T("webdav.connectedCreatedDir", effectiveDir)
	}
	return i18n.T("webdav.connectedOK", targetDirURL)
}
