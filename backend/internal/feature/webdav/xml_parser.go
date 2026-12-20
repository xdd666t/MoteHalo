package webdav

import (
	"encoding/xml"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	status2xxRe = regexp.MustCompile(`\b2\d{2}\b`)
	statusErrRe = regexp.MustCompile(`\b[45]\d{2}\b`)
)

type xmlMultistatus struct {
	Responses []xmlResponse `xml:"response"`
}

type xmlResponse struct {
	Href      string        `xml:"href"`
	Status    string        `xml:"status"`
	Propstats []xmlPropstat `xml:"propstat"`
	Prop      *xmlProp      `xml:"prop"`
}

type xmlPropstat struct {
	Prop   xmlProp `xml:"prop"`
	Status string  `xml:"status"`
}

type xmlProp struct {
	ResourceType     *xmlResourceType `xml:"resourcetype"`
	GetContentLength string           `xml:"getcontentlength"`
	GetLastModified  string           `xml:"getlastmodified"`
	GetETag          string           `xml:"getetag"`
}

type xmlResourceType struct {
	Collection *struct{} `xml:"collection"`
}

func isSuccessfulStatusText(statusText string) bool {
	trimmed := strings.TrimSpace(statusText)
	if trimmed == "" {
		return true
	}
	return status2xxRe.MatchString(trimmed) && !statusErrRe.MatchString(trimmed)
}

func extractNormalizedPathname(rawHref string) (pathname string, endsWithSlash bool) {
	trimmed := strings.TrimSpace(rawHref)
	if trimmed == "" {
		return "", false
	}
	if idx := strings.IndexAny(trimmed, "?#"); idx != -1 {
		trimmed = trimmed[:idx]
	}
	p := trimmed
	if strings.HasPrefix(strings.ToLower(trimmed), "http://") || strings.HasPrefix(strings.ToLower(trimmed), "https://") {
		if u, err := url.Parse(trimmed); err == nil {
			p = u.EscapedPath()
		}
	}
	endsWithSlash = strings.HasSuffix(p, "/")
	rawSegs := strings.Split(p, "/")
	segs := make([]string, 0, len(rawSegs))
	for _, s := range rawSegs {
		if s == "" {
			continue
		}
		if dec, err := url.PathUnescape(s); err == nil {
			segs = append(segs, dec)
		} else {
			segs = append(segs, s)
		}
	}
	return "/" + strings.Join(segs, "/"), endsWithSlash
}

func extractActiveProps(resp xmlResponse) []xmlProp {
	if len(resp.Propstats) > 0 {
		props := make([]xmlProp, 0, len(resp.Propstats))
		for _, ps := range resp.Propstats {
			if isSuccessfulStatusText(ps.Status) {
				props = append(props, ps.Prop)
			}
		}
		return props
	}
	if !isSuccessfulStatusText(resp.Status) {
		return nil
	}
	if resp.Prop != nil {
		return []xmlProp{*resp.Prop}
	}
	return []xmlProp{{}}
}

func isCollectionProps(props []xmlProp) bool {
	for _, p := range props {
		if p.ResourceType != nil && p.ResourceType.Collection != nil {
			return true
		}
	}
	return false
}

func parseHTTPDateMs(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	layouts := []string{time.RFC1123, time.RFC1123Z, time.RFC850, time.ANSIC, time.RFC3339}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UnixMilli(), true
		}
	}
	return 0, false
}

// ParseWebdavPropfindXML 解析 PROPFIND Depth:1 响应，返回按时间倒序排列的合法备份列表。
func ParseWebdavPropfindXML(xmlBody, baseDirURL string) []RemoteBackupItem {
	cleaned := strings.TrimSpace(strings.TrimPrefix(xmlBody, "\uFEFF"))
	if cleaned == "" {
		return []RemoteBackupItem{}
	}
	var ms xmlMultistatus
	if err := xml.Unmarshal([]byte(cleaned), &ms); err != nil {
		return []RemoteBackupItem{}
	}

	basePathname, _ := extractNormalizedPathname(baseDirURL)
	byName := make(map[string]RemoteBackupItem)

	for _, r := range ms.Responses {
		href := strings.TrimSpace(r.Href)
		if href == "" {
			continue
		}
		pathname, endsWithSlash := extractNormalizedPathname(href)
		if pathname == "" || pathname == "/" || endsWithSlash || (basePathname != "" && pathname == basePathname) {
			continue
		}
		props := extractActiveProps(r)
		if len(props) == 0 || isCollectionProps(props) {
			continue
		}
		segs := strings.Split(strings.Trim(pathname, "/"), "/")
		fileName := segs[len(segs)-1]
		if !IsBackupFileName(fileName) {
			continue
		}

		var sizeBytes int64
		var lastMod int64
		var etag string
		for _, p := range props {
			if sizeBytes == 0 && strings.TrimSpace(p.GetContentLength) != "" {
				if n, err := strconv.ParseInt(strings.TrimSpace(p.GetContentLength), 10, 64); err == nil && n >= 0 {
					sizeBytes = n
				}
			}
			if lastMod == 0 && strings.TrimSpace(p.GetLastModified) != "" {
				if ts, ok := parseHTTPDateMs(p.GetLastModified); ok {
					lastMod = ts
				}
			}
			if etag == "" && strings.TrimSpace(p.GetETag) != "" {
				e := strings.TrimSpace(p.GetETag)
				e = strings.TrimPrefix(strings.TrimPrefix(e, "W/"), "w/")
				etag = strings.Trim(e, `"`)
			}
		}

		createdAt, ok := ParseBackupFileTimestamp(fileName)
		if !ok {
			createdAt = lastMod
		}

		byName[fileName] = RemoteBackupItem{
			FileName:     fileName,
			Href:         href,
			Encrypted:    true,
			SizeBytes:    sizeBytes,
			LastModified: lastMod,
			ETag:         etag,
			CreatedAt:    createdAt,
		}
	}

	out := make([]RemoteBackupItem, 0, len(byName))
	for _, item := range byName {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].FileName > out[j].FileName
	})
	return out
}

// ParseChildCollectionNames 解析根目录 PROPFIND 响应中的直接子集合，并优先排布坚果云默认目录。
func ParseChildCollectionNames(xmlBody, baseDirURL string) []string {
	cleaned := strings.TrimSpace(strings.TrimPrefix(xmlBody, "\uFEFF"))
	if cleaned == "" {
		return nil
	}
	var ms xmlMultistatus
	if err := xml.Unmarshal([]byte(cleaned), &ms); err != nil {
		return nil
	}
	basePathname, _ := extractNormalizedPathname(baseDirURL)
	prefix := "/"
	if basePathname != "/" {
		prefix = basePathname + "/"
	}

	seen := make(map[string]struct{})
	names := make([]string, 0, 8)
	for _, r := range ms.Responses {
		pathname, endsWithSlash := extractNormalizedPathname(r.Href)
		if pathname == "" || pathname == basePathname || !strings.HasPrefix(pathname, prefix) {
			continue
		}
		rel := strings.TrimRight(strings.TrimPrefix(pathname, prefix), "/")
		if rel == "" || strings.Contains(rel, "/") {
			continue
		}
		props := extractActiveProps(r)
		if len(props) == 0 {
			continue
		}
		if !isCollectionProps(props) && !endsWithSlash {
			continue
		}
		if _, ok := seen[rel]; !ok {
			seen[rel] = struct{}{}
			names = append(names, rel)
		}
	}

	priority := func(name string) int {
		switch strings.ToLower(name) {
		// @i18n-ignore: Jianguoyun/Nutstore server default Chinese root folder name
		case "我的坚果云":
			return 0
		case "my nutstore":
			return 1
		default:
			return 99
		}
	}
	sort.SliceStable(names, func(i, j int) bool {
		return priority(names[i]) < priority(names[j])
	})
	return names
}
