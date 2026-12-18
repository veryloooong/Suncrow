package db

import (
	"reflect"
	"testing"
)

func TestApplyJobTargetFiltersPatternsAndKnownAssets(t *testing.T) {
	known := map[string]bool{}
	addKnownAssetKeys(known, "api.example.com", "10.0.0.5", "https://app.example.com/login")

	targets := []string{
		"api.example.com",               // known domain
		"10.0.0.5",                      // known IP
		"https://app.example.com/login", // known URL
		"https://app.example.com/other", // same host as a known URL
		"dev.example.com",
		"staging.example.com",
		"prod.example.net",
	}
	got := applyJobTargetFilters(targets, []string{"dev.", "STAGING"}, known)
	want := []string{"prod.example.net"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered targets = %v, want %v", got, want)
	}
}

func TestApplyJobTargetFiltersKeepsEverythingWithoutFilters(t *testing.T) {
	targets := []string{"a.example.com", "b.example.com"}
	if got := applyJobTargetFilters(targets, nil, nil); !reflect.DeepEqual(got, targets) {
		t.Fatalf("no filters changed targets: %v", got)
	}
}
