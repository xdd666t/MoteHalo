package feedparse

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
)

const (
	OfferCatDaily   = "daily"
	OfferCatWeekly  = "weekly"
	OfferCatMonthly = "monthly"
	OfferCatOther   = "other"
)

var (
	cnyValueRe     = regexp.MustCompile(`[≈~]?\s*[¥￥]\s*([0-9]+(?:\.[0-9]+)?)`)
	deadlineDateRe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})(?:\s+(\d{2}:\d{2}))?`)
)

// OfferItem 描述单条结构化免费额度/羊毛情报条目。
type OfferItem struct {
	ID             string   `json:"id"`
	FeedID         string   `json:"feedId"`
	Fingerprint    string   `json:"fingerprint"`
	Category       string   `json:"category"` // daily | weekly | monthly | other
	Title          string   `json:"title"`
	Provider       string   `json:"provider"`
	ValueText      string   `json:"valueText"`
	CNYValue       float64  `json:"cnyValue"`
	HowToClaim     string   `json:"howToClaim"`
	UsableModels   string   `json:"usableModels"`
	Thresholds     []string `json:"thresholds"`
	ValidityText   string   `json:"validityText"`
	DeadlineAt     int64    `json:"deadlineAt,omitempty"`
	DeadlineText   string   `json:"deadlineText,omitempty"`
	VerifiedAtText string   `json:"verifiedAtText,omitempty"`
	ClaimURL       string   `json:"claimUrl"`
	DiffStatus     string   `json:"diffStatus"` // "" | "new" | "changed" | "removed"
	ExpiringSoon   bool     `json:"expiringSoon"`
	FirstSeenAt    int64    `json:"firstSeenAt"`
	LastSeenAt     int64    `json:"lastSeenAt"`
	RemovedAt      int64    `json:"removedAt,omitempty"`

	// 合并自 freebies_offer_states 的个人追踪字段
	TrackStatus string `json:"trackStatus"` // none | watching | claimed | ignored
	Starred     bool   `json:"starred"`
	LinkedKeyID string `json:"linkedKeyId,omitempty"`
	Note        string `json:"note,omitempty"`
}

func BeijingLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

func NormalizeCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case OfferCatDaily, "每日", "每天": // @i18n-ignore: AIHOT Chinese feed parser token
		return OfferCatDaily
	case OfferCatWeekly, "每周": // @i18n-ignore: AIHOT Chinese feed parser token
		return OfferCatWeekly
	case OfferCatMonthly, "每月": // @i18n-ignore: AIHOT Chinese feed parser token
		return OfferCatMonthly
	default:
		return OfferCatOther
	}
}

func OfferStableID(feedID, title, claimURL string) string {
	key := strings.ToLower(strings.TrimSpace(feedID)) + "|" + strings.ToLower(strings.TrimSpace(title))
	if strings.TrimSpace(claimURL) != "" {
		key += "|" + strings.TrimSpace(claimURL)
	}
	sum := sha256.Sum256([]byte(key))
	return "off_" + hex.EncodeToString(sum[:8])
}

func OfferFingerprint(it OfferItem) string {
	raw := strings.Join([]string{
		it.Category, it.Title, it.Provider, it.ValueText, it.HowToClaim,
		it.UsableModels, strings.Join(it.Thresholds, ","), it.ValidityText,
		it.DeadlineText, it.ClaimURL,
	}, "|")
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:12])
}

func ParseCNYValue(valueText string) float64 {
	m := cnyValueRe.FindStringSubmatch(valueText)
	if len(m) < 2 {
		return 0
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func ParseDeadlineMs(deadlineText string) int64 {
	m := deadlineDateRe.FindStringSubmatch(deadlineText)
	if len(m) < 2 {
		return 0
	}
	hhmm := "23:59"
	if len(m) >= 3 && m[2] != "" {
		hhmm = m[2]
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", m[1]+" "+hhmm, BeijingLocation())
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

func splitThresholds(raw string) []string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return []string{}
	}
	// @i18n-ignore: AIHOT Chinese feed delimiter normalization
	repl := strings.NewReplacer("、", ",", "，", ",", ";", ",", "；", ",")
	parts := strings.Split(repl.Replace(clean), ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func mapSectionToCategory(heading string) string {
	h := strings.TrimSpace(heading)
	switch {
	case strings.Contains(h, "每天") || strings.Contains(strings.ToLower(h), "daily"): // @i18n-ignore: AIHOT Chinese feed parser token
		return OfferCatDaily
	case strings.Contains(h, "每周") || strings.Contains(strings.ToLower(h), "weekly"): // @i18n-ignore: AIHOT Chinese feed parser token
		return OfferCatWeekly
	case strings.Contains(h, "每月") || strings.Contains(strings.ToLower(h), "monthly"): // @i18n-ignore: AIHOT Chinese feed parser token
		return OfferCatMonthly
	default:
		return OfferCatOther
	}
}

func applyAihotField(cur *OfferItem, line string) {
	body := strings.TrimPrefix(line, "- ")
	// @i18n-ignore: AIHOT Chinese feed key-value colon separator
	idx := strings.Index(body, "：")
	sepLen := len("：") // @i18n-ignore: AIHOT Chinese feed key-value colon separator
	if idx < 0 {
		idx = strings.Index(body, ":")
		sepLen = 1
	}
	if idx <= 0 {
		return
	}
	k := strings.TrimSpace(body[:idx])
	v := strings.TrimSpace(body[idx+sepLen:])
	switch k {
	case "提供方", "Provider": // @i18n-ignore: AIHOT Chinese feed parser token
		cur.Provider = v
	case "能领多少", "额度", "Value": // @i18n-ignore: AIHOT Chinese feed parser token
		cur.ValueText = v
	case "怎么领", "领取方式", "How": // @i18n-ignore: AIHOT Chinese feed parser token
		cur.HowToClaim = v
	case "能用在", "适用模型", "Models": // @i18n-ignore: AIHOT Chinese feed parser token
		cur.UsableModels = v
	case "门槛", "要求", "Thresholds": // @i18n-ignore: AIHOT Chinese feed parser token
		cur.Thresholds = splitThresholds(v)
	case "有效期", "Validity": // @i18n-ignore: AIHOT Chinese feed parser token
		cur.ValidityText = v
	case "截止", "截止时间", "Deadline": // @i18n-ignore: AIHOT Chinese feed parser token
		cur.DeadlineText = v
	case "核实", "Verified": // @i18n-ignore: AIHOT Chinese feed parser token
		cur.VerifiedAtText = v
	case "去领", "链接", "URL": // @i18n-ignore: AIHOT Chinese feed parser token
		cur.ClaimURL = v
	}
}

// ParseAihotMarkdown 解析 https://aihot.news/free-tokens.md 格式的羊毛情报 Markdown 文档。
func ParseAihotMarkdown(feedID, md string) (sourceUpdated string, items []OfferItem) {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	currentCat := OfferCatOther
	inAnswerHint := false
	var cur *OfferItem

	flush := func() {
		if cur == nil || strings.TrimSpace(cur.Title) == "" {
			cur = nil
			return
		}
		if cur.Thresholds == nil {
			cur.Thresholds = []string{}
		}
		cur.CNYValue = ParseCNYValue(cur.ValueText)
		if cur.DeadlineText != "" {
			cur.DeadlineAt = ParseDeadlineMs(cur.DeadlineText)
		}
		cur.ID = OfferStableID(feedID, cur.Title, cur.ClaimURL)
		cur.Fingerprint = OfferFingerprint(*cur)
		items = append(items, *cur)
		cur = nil
	}

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "- 更新：") && cur == nil { // @i18n-ignore: AIHOT Chinese feed parser token
			sourceUpdated = strings.TrimSpace(strings.TrimPrefix(line, "- 更新：")) // @i18n-ignore: AIHOT Chinese feed parser token
			continue
		}
		if strings.HasPrefix(line, "## ") {
			flush()
			sec := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			inAnswerHint = strings.Contains(sec, "回答提示") // @i18n-ignore: AIHOT Chinese feed parser token
			if !inAnswerHint {
				currentCat = mapSectionToCategory(sec)
			}
			continue
		}
		if inAnswerHint {
			continue
		}
		if strings.HasPrefix(line, "### ") {
			flush()
			cur = &OfferItem{
				FeedID:     feedID,
				Category:   currentCat,
				Title:      strings.TrimSpace(strings.TrimPrefix(line, "### ")),
				Thresholds: []string{},
			}
			continue
		}
		if cur != nil && strings.HasPrefix(line, "- ") {
			applyAihotField(cur, line)
		}
	}
	flush()
	return sourceUpdated, items
}

// ParseCustomJSONFeed 解析自定义 JSON 羊毛订阅源（支持数组或 { updatedAt, items } 包装）。
func ParseCustomJSONFeed(feedID string, raw []byte) (string, []OfferItem, error) {
	type rawEntry struct {
		Category     string   `json:"category"`
		Title        string   `json:"title"`
		Provider     string   `json:"provider"`
		ValueText    string   `json:"valueText"`
		CNYValue     float64  `json:"cnyValue"`
		HowToClaim   string   `json:"howToClaim"`
		UsableModels string   `json:"usableModels"`
		Thresholds   []string `json:"thresholds"`
		ValidityText string   `json:"validityText"`
		DeadlineText string   `json:"deadlineText"`
		ClaimURL     string   `json:"claimUrl"`
	}
	var sourceUpdated string
	var list []rawEntry
	var wrapped struct {
		UpdatedAt string     `json:"updatedAt"`
		Items     []rawEntry `json:"items"`
	}
	if err := json.Unmarshal(raw, &wrapped); err == nil && len(wrapped.Items) > 0 {
		sourceUpdated = wrapped.UpdatedAt
		list = wrapped.Items
	} else if err2 := json.Unmarshal(raw, &list); err2 != nil {
		return "", nil, fmt.Errorf("%s: %w", i18n.T("freebies.invalidJSONFeed"), err2)
	}
	out := make([]OfferItem, 0, len(list))
	for _, e := range list {
		if strings.TrimSpace(e.Title) == "" {
			continue
		}
		it := OfferItem{
			FeedID:       feedID,
			Category:     NormalizeCategory(e.Category),
			Title:        strings.TrimSpace(e.Title),
			Provider:     strings.TrimSpace(e.Provider),
			ValueText:    strings.TrimSpace(e.ValueText),
			CNYValue:     e.CNYValue,
			HowToClaim:   strings.TrimSpace(e.HowToClaim),
			UsableModels: strings.TrimSpace(e.UsableModels),
			Thresholds:   e.Thresholds,
			ValidityText: strings.TrimSpace(e.ValidityText),
			DeadlineText: strings.TrimSpace(e.DeadlineText),
			ClaimURL:     strings.TrimSpace(e.ClaimURL),
		}
		if it.Thresholds == nil {
			it.Thresholds = []string{}
		}
		if it.CNYValue == 0 {
			it.CNYValue = ParseCNYValue(it.ValueText)
		}
		if it.DeadlineText != "" {
			it.DeadlineAt = ParseDeadlineMs(it.DeadlineText)
		}
		it.ID = OfferStableID(feedID, it.Title, it.ClaimURL)
		it.Fingerprint = OfferFingerprint(it)
		out = append(out, it)
	}
	return sourceUpdated, out, nil
}
