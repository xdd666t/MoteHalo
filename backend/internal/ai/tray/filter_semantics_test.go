package tray

import (
	"reflect"
	"testing"

	"motehalo/backend/internal/ai/spi"
)

func TestParseTabFilterMigratesLegacyHealthValues(t *testing.T) {
	f := parseTabFilter(`{"healthFilters":["Reauth","abnormal","healthy"],"health":"reauth"}`)
	if want := []string{"abnormal", "healthy"}; !reflect.DeepEqual(f.HealthFilters, want) {
		t.Fatalf("healthFilters = %v, want %v", f.HealthFilters, want)
	}
	if f.Health != "abnormal" {
		t.Fatalf("health = %q, want abnormal", f.Health)
	}
}

func TestFilterTagsAndHealthUseAnyOfSemantics(t *testing.T) {
	accs := []spi.AccountProjection{
		{ID: "a", Health: "healthy", Tags: []string{"vip"}},
		{ID: "b", Health: "abnormal", Tags: []string{"trial"}},
		{ID: "c", Health: "healthy", Tags: []string{"other"}},
	}
	got := filterAndSortProjections(accs, parseTabFilter(`{"tagFilters":["vip","trial"]}`), "", false, 0)
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("tag any-of filter returned %+v", got)
	}
	got = filterAndSortProjections(accs, parseTabFilter(`{"healthFilters":["abnormal"]}`), "", false, 0)
	if len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("health filter returned %+v", got)
	}
}

func TestFilterExcludeTagSemantics(t *testing.T) {
	accs := []spi.AccountProjection{
		{ID: "a", Health: "healthy", Tags: []string{"主力", "降智"}},
		{ID: "b", Health: "healthy", Tags: []string{"主力"}},
		{ID: "c", Health: "healthy", Tags: []string{"备用"}},
	}
	fltOnlyExclude := parseTabFilter(`{"excludeTagFilters":["降智"]}`)
	if !fltOnlyExclude.active() {
		t.Fatal("expected excludeTagFilters to make filter active")
	}
	got := filterAndSortProjections(accs, fltOnlyExclude, "", false, 0)
	if len(got) != 2 || got[0].ID != "b" || got[1].ID != "c" {
		t.Fatalf("exclude filter returned %+v", got)
	}
	fltCombined := parseTabFilter(`{"tagFilters":["主力"],"excludeTagFilters":["降智"]}`)
	got = filterAndSortProjections(accs, fltCombined, "", false, 0)
	if len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("combined include+exclude filter returned %+v", got)
	}
}
