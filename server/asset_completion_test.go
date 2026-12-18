package server

import (
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
)

func TestScreenshotCompletionLaneRequiresReadableArtifact(t *testing.T) {
	id := int64(7)
	asset := &db.Asset{Type: "service", URL: "https://example.com", ScreenshotArtifactID: &id}

	lane := screenshotCompletionLane(asset, false)
	if lane.State != db.CompletionPending || lane.Reason != "screenshot_unavailable" {
		t.Fatalf("missing artifact lane = %+v", lane)
	}
	if lane := screenshotCompletionLane(asset, true); lane.State != db.CompletionDone {
		t.Fatalf("readable artifact lane = %+v, want done", lane)
	}
}

func TestScreenshotCompletionLaneSkipsNonRenderableResponses(t *testing.T) {
	noContent := 204
	redirect := 301
	asset := &db.Asset{Type: "service", URL: "https://example.com", StatusCode: &noContent}
	if lane := screenshotCompletionLane(asset, false); lane.State != db.CompletionSkipped || lane.Reason != "no_content" {
		t.Fatalf("204 lane = %+v", lane)
	}
	asset.StatusCode = &redirect
	asset.ScreenshotAttempts = 2
	if lane := screenshotCompletionLane(asset, false); lane.State != db.CompletionPending {
		t.Fatalf("redirect before retry cap = %+v", lane)
	}
	asset.ScreenshotAttempts = 3
	if lane := screenshotCompletionLane(asset, false); lane.State != db.CompletionSkipped || lane.Reason != "no_renderable_page" {
		t.Fatalf("redirect after retry cap = %+v", lane)
	}
}

func TestHTTPCompletionLaneRequiresLiveTask(t *testing.T) {
	asset := &db.Asset{Type: "service", URL: "https://example.com"}
	lane := httpCompletionLane(asset, db.CompletionRow{}, false, false)
	if lane.State != db.CompletionSkipped || lane.Reason != "no_task" {
		t.Fatalf("no-task lane = %+v, want skipped no_task", lane)
	}
	lane = httpCompletionLane(asset, db.CompletionRow{}, false, true)
	if lane.State != db.CompletionPending || lane.Reason != "awaiting_probe" {
		t.Fatalf("live-task lane = %+v, want pending awaiting_probe", lane)
	}
	asset.ProbeAttempts = 3
	lane = httpCompletionLane(asset, db.CompletionRow{}, false, true)
	if lane.State != db.CompletionPending || lane.Reason != "probe_backoff" {
		t.Fatalf("backoff lane = %+v, want pending probe_backoff", lane)
	}
}

func TestHTTPCompletionLaneRequiresStructuredDetail(t *testing.T) {
	status := 200
	asset := &db.Asset{Type: "service", URL: "https://example.com", StatusCode: &status, TaskIDs: []int64{1}}
	lane := httpCompletionLane(asset, db.CompletionRow{State: db.CompletionDone}, false, true)
	if lane.State != db.CompletionPending || lane.Reason != "details_missing" {
		t.Fatalf("summary-only lane = %+v, want pending details_missing", lane)
	}
	if lane := httpCompletionLane(asset, db.CompletionRow{State: db.CompletionDone}, true, true); lane.State != db.CompletionDone {
		t.Fatalf("detailed lane = %+v, want done", lane)
	}
}

func TestCompletionIdentitySubject(t *testing.T) {
	cases := []struct {
		item db.CompletionCandidate
		want string
	}{
		{db.CompletionCandidate{Type: "ip", IP: "203.0.113.9", Domain: "edge.example.com"}, "203.0.113.9"},
		{db.CompletionCandidate{Type: "subdomain", Domain: "api.example.com", RootDomain: "example.com", IP: "203.0.113.9"}, "example.com"},
		{db.CompletionCandidate{Type: "root_domain", Domain: "example.com", IP: "203.0.113.9"}, "example.com"},
		{db.CompletionCandidate{Type: "subdomain", Domain: "api.example.com"}, "api.example.com"},
	}
	for _, tc := range cases {
		if got := completionIdentitySubject(tc.item); got != tc.want {
			t.Fatalf("completionIdentitySubject(%+v) = %q, want %q", tc.item, got, tc.want)
		}
	}
}
