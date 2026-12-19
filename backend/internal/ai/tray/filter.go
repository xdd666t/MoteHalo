package tray

import (
	"encoding/json"
	"sort"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

type tabFilterState struct {
	Query         string   `json:"query"`
	SearchQuery   string   `json:"searchQuery"`
	GroupID       string   `json:"groupId"`
	GroupFilters  []string `json:"groupFilters"`
	PartitionKey  string   `json:"partitionKey"`
	TierFilters       []string `json:"tierFilters"`
	HealthFilters     []string `json:"healthFilters"`
	TagFilters        []string `json:"tagFilters"`
	ExcludeTagFilters []string `json:"excludeTagFilters"`
	CheckinFilter     string   `json:"checkinFilter"`
	SortBy        string   `json:"sortBy"`

	// 兼容旧版单值字段
	Tier      string `json:"tier"`
	Health    string `json:"health"`
	Partition string `json:"partition"`
	Sort      string `json:"sort"`
}

func (f tabFilterState) effectiveGroupFilters() []string {
	if len(f.GroupFilters) > 0 {
		return f.GroupFilters
	}
	if f.GroupID != "" {
		return []string{f.GroupID}
	}
	return nil
}

func (f tabFilterState) effectivePartition() string {
	if f.PartitionKey != "" && f.PartitionKey != "all" {
		return f.PartitionKey
	}
	if f.Partition != "" && f.Partition != "all" {
		return f.Partition
	}
	return ""
}

func (f tabFilterState) effectiveTierFilters() []string {
	if len(f.TierFilters) > 0 {
		return f.TierFilters
	}
	if f.Tier != "" && f.Tier != "all" {
		return []string{f.Tier}
	}
	return nil
}

func (f tabFilterState) effectiveHealthFilters() []string {
	if len(f.HealthFilters) > 0 {
		return f.HealthFilters
	}
	if f.Health != "" && f.Health != "all" {
		return []string{f.Health}
	}
	return nil
}

func (f tabFilterState) effectiveSort() string {
	s := strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(f.SortBy, f.Sort)))
	switch s {
	case "quota_desc", "score_desc", "quota", "score":
		return "quota_desc"
	case "quota_asc", "score_asc":
		return "quota_asc"
	case "reset_asc":
		return "reset_asc"
	case "recent":
		return "recent"
	case "alpha", "title":
		return "alpha"
	default:
		return "manual"
	}
}

func (f tabFilterState) active() bool {
	return f.Query != "" ||
		len(f.effectiveGroupFilters()) > 0 ||
		f.effectivePartition() != "" ||
		len(f.effectiveTierFilters()) > 0 ||
		len(f.effectiveHealthFilters()) > 0 ||
		len(f.TagFilters) > 0 ||
		len(f.ExcludeTagFilters) > 0 ||
		(f.CheckinFilter != "" && f.CheckinFilter != "all")
}

func normalizeStringSliceLower(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.ToLower(strings.TrimSpace(s)); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// normalizeHealthValue 把已落盘的旧筛选值 reauth 向前迁移为统一的 abnormal。
func normalizeHealthValue(s string) string {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "reauth" {
		return "abnormal"
	}
	return t
}

func normalizeHealthFilters(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		t := normalizeHealthValue(s)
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

func normalizeStringSliceTrim(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func parseTabFilter(raw string) tabFilterState {
	var f tabFilterState
	if strings.TrimSpace(raw) == "" {
		return f
	}
	_ = json.Unmarshal([]byte(raw), &f)
	f.Query = strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(f.Query, f.SearchQuery)))
	f.GroupID = strings.TrimSpace(f.GroupID)
	f.GroupFilters = normalizeStringSliceTrim(f.GroupFilters)
	f.PartitionKey = strings.ToLower(strings.TrimSpace(f.PartitionKey))
	f.Partition = strings.ToLower(strings.TrimSpace(f.Partition))
	f.TierFilters = normalizeStringSliceLower(f.TierFilters)
	f.Tier = strings.ToLower(strings.TrimSpace(f.Tier))
	f.HealthFilters = normalizeHealthFilters(f.HealthFilters)
	f.Health = normalizeHealthValue(f.Health)
	f.TagFilters = normalizeStringSliceLower(f.TagFilters)
	f.ExcludeTagFilters = normalizeStringSliceLower(f.ExcludeTagFilters)
	f.CheckinFilter = strings.ToLower(strings.TrimSpace(f.CheckinFilter))
	f.SortBy = strings.ToLower(strings.TrimSpace(f.SortBy))
	f.Sort = strings.ToLower(strings.TrimSpace(f.Sort))
	return f
}

func matchesPartitionFilter(partitionKey, partFilter string) bool {
	if partFilter == "" {
		return true
	}
	pk := strings.ToLower(strings.TrimSpace(partitionKey))
	switch partFilter {
	case "cn":
		return pk == "cn" || strings.HasSuffix(pk, "_cn")
	case "global":
		return pk != "cn" && !strings.HasSuffix(pk, "_cn")
	default:
		return pk == partFilter
	}
}

func matchesGroupFilters(groupID string, groupFilters []string) bool {
	if len(groupFilters) == 0 {
		return true
	}
	for _, gf := range groupFilters {
		if gf == "__ungrouped__" && strings.TrimSpace(groupID) == "" {
			return true
		}
		if groupID == gf {
			return true
		}
	}
	return false
}

func matchesTagFilters(tags, include, exclude []string) bool {
	if len(include) == 0 && len(exclude) == 0 {
		return true
	}
	tagSet := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		if clean := strings.ToLower(strings.TrimSpace(t)); clean != "" {
			tagSet[clean] = struct{}{}
		}
	}
	for _, excl := range exclude {
		if _, ok := tagSet[excl]; ok {
			return false
		}
	}
	if len(include) == 0 {
		return true
	}
	for _, want := range include {
		if _, ok := tagSet[want]; ok {
			return true
		}
	}
	return false
}

func matchesProjectionFilter(a spi.AccountProjection, flt tabFilterState, groupFilters, tierFilters, healthFilters []string, partFilter string) bool {
	if flt.Query != "" {
		hay := strings.ToLower(a.SearchHaystack + " " + a.Title + " " + a.Subtitle + " " + a.PlanLabel)
		if !strings.Contains(hay, flt.Query) {
			return false
		}
	}
	if !matchesPartitionFilter(a.PartitionKey, partFilter) {
		return false
	}
	if len(tierFilters) > 0 && !containsLower(tierFilters, a.TierKey) {
		return false
	}
	if len(healthFilters) > 0 && !containsLower(healthFilters, a.Health) {
		return false
	}
	if flt.CheckinFilter == "checked" && !a.CheckedInToday {
		return false
	}
	if flt.CheckinFilter == "unchecked" && (!a.CanCheckin || a.CheckedInToday) {
		return false
	}
	if !matchesGroupFilters(a.GroupID, groupFilters) {
		return false
	}
	return matchesTagFilters(a.Tags, flt.TagFilters, flt.ExcludeTagFilters)
}

func compareProjectionsBySortKey(a, b spi.AccountProjection, sortKey string) (less bool, decided bool) {
	switch sortKey {
	case "quota_asc":
		return a.Score < b.Score, a.Score != b.Score
	case "reset_asc":
		ri, rj := a.ResetAtMs, b.ResetAtMs
		if ri <= 0 {
			ri = 1<<62 - 1
		}
		if rj <= 0 {
			rj = 1<<62 - 1
		}
		return ri < rj, ri != rj
	case "recent":
		return a.LastUsedAt > b.LastUsedAt, a.LastUsedAt != b.LastUsedAt
	case "alpha":
		ti, tj := strings.ToLower(a.Title), strings.ToLower(b.Title)
		return ti < tj, ti != tj
	default:
		return a.Score > b.Score, a.Score != b.Score
	}
}

func filterAndSortProjections(all []spi.AccountProjection, flt tabFilterState, activeID string, currentFirst bool) []spi.AccountProjection {
	groupFilters := flt.effectiveGroupFilters()
	partFilter := flt.effectivePartition()
	tierFilters := flt.effectiveTierFilters()
	healthFilters := flt.effectiveHealthFilters()

	out := make([]spi.AccountProjection, 0, len(all))
	for _, a := range all {
		if matchesProjectionFilter(a, flt, groupFilters, tierFilters, healthFilters, partFilter) {
			out = append(out, a)
		}
	}

	sortKey := flt.effectiveSort()
	sort.SliceStable(out, func(i, j int) bool {
		if currentFirst && activeID != "" {
			ai, aj := out[i].ID == activeID, out[j].ID == activeID
			if ai != aj {
				return ai
			}
		}
		less, decided := compareProjectionsBySortKey(out[i], out[j], sortKey)
		return decided && less
	})
	return out
}

func containsLower(list []string, target string) bool {
	want := strings.ToLower(strings.TrimSpace(target))
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
