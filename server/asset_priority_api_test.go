package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

func TestParsePriorityCompanyQuery(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantID     int64
		unassigned bool
		wantErr    bool
	}{
		{name: "all companies", query: ""},
		{name: "company", query: "?company_id=42", wantID: 42},
		{name: "unassigned", query: "?unassigned=true", unassigned: true},
		{name: "unassigned wins over company", query: "?unassigned=1&company_id=42", unassigned: true},
		{name: "invalid company", query: "?company_id=zero", wantErr: true},
		{name: "non-positive company", query: "?company_id=0", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest("GET", "/api/asset-priorities"+tt.query, nil)
			companyID, unassigned, err := parsePriorityCompanyQuery(request)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if unassigned != tt.unassigned {
				t.Fatalf("unassigned=%v, want %v", unassigned, tt.unassigned)
			}
			gotID := int64(0)
			if companyID != nil {
				gotID = *companyID
			}
			if gotID != tt.wantID {
				t.Fatalf("companyID=%d, want %d", gotID, tt.wantID)
			}
		})
	}
}

func TestParsePriorityAssetQuery(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		wantID  int64
		wantErr bool
	}{
		{name: "absent", query: ""},
		{name: "valid asset", query: "?asset_id=42", wantID: 42},
		{name: "invalid asset", query: "?asset_id=abc", wantErr: true},
		{name: "non-positive asset", query: "?asset_id=0", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest("GET", "/api/asset-priorities"+tt.query, nil)
			assetID, err := parsePriorityAssetQuery(request)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if assetID != tt.wantID {
				t.Fatalf("assetID=%d, want %d", assetID, tt.wantID)
			}
		})
	}
}

func TestAssetPriorityFieldIsReturnedByAssetList(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	defer m.Close()
	s := &Server{m: m}
	marker := fmt.Sprintf("asset-priority-list-%d", time.Now().UnixNano())

	var companyID, assetID int64
	if err := m.pg.QueryRow(`INSERT INTO companies(name,nkey) VALUES($1,$1) RETURNING id`, marker).Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.pg.Exec(`DELETE FROM companies WHERE id=$1`, companyID) })
	if err := m.pg.QueryRow(`INSERT INTO assets(type,domain,root_domain,company_id) VALUES('subdomain',$1,$1,$2) RETURNING id`,
		marker+".example.test", companyID).Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.pg.Exec(`DELETE FROM assets WHERE id=$1`, assetID) })

	now := time.Now().UTC()
	score := 72.0
	if _, err := m.pg.Assets().UpsertAssetEntryScore(db.AssetEntryScoreInput{
		AssetID: assetID, EntryKind: "asset", EntryKey: "self",
		PriorityScore: &score, PriorityBand: "high", Confidence: &score,
		ProfileCompleteness: &score, ProfileStatus: "incomplete", ScoreStatus: "current",
		Components:  map[string]any{"weakness": map[string]any{"rating": 3}},
		Reasons:     []map[string]any{{"selection_reason": "asset list field test"}},
		MissingData: []string{}, ModelVersion: "test-priority",
		ProfileModelVersion: "test-profile", EvidenceUpdatedAt: &now,
	}); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	s.listAssets(rec, httptest.NewRequest(http.MethodGet,
		fmt.Sprintf("/api/assets?type=subdomain&company_id=%d", companyID), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list assets status=%d body=%s", rec.Code, rec.Body.String())
	}
	var list struct {
		Assets []struct {
			ID       int64                    `json:"id"`
			Priority *db.AssetPrioritySummary `json:"priority"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Assets) != 1 || list.Assets[0].Priority == nil {
		t.Fatalf("asset list response=%s, want one asset with priority", rec.Body.String())
	}
	if got := list.Assets[0].Priority.PriorityScore; got == nil || *got != score {
		t.Fatalf("asset priority score=%v, want %v", got, score)
	}

	rec = httptest.NewRecorder()
	s.globalAssetPriorities(rec, httptest.NewRequest(http.MethodGet,
		fmt.Sprintf("/api/asset-priorities?asset_id=%d", assetID), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("asset priority entries status=%d body=%s", rec.Code, rec.Body.String())
	}
	var entries struct {
		Total int `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	if entries.Total != 1 {
		t.Fatalf("asset priority entries total=%d, want 1", entries.Total)
	}

	rec = httptest.NewRecorder()
	s.refreshGlobalAssetPriorities(rec, httptest.NewRequest(http.MethodPost,
		fmt.Sprintf("/api/asset-priorities/refresh?asset_id=%d", assetID), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("single-asset priority refresh status=%d body=%s", rec.Code, rec.Body.String())
	}
}
