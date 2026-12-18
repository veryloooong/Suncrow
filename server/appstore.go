package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/scan/appstore"
)

func (s *Server) appStoreConnectorStore(w http.ResponseWriter) *db.AppStoreConnectorStore {
	if s.m == nil || s.m.PG() == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return nil
	}
	return s.m.PG().AppStoreConnectors()
}

// GET /api/asset-sources/appstore/connectors
func (s *Server) appStoreConnectorList(w http.ResponseWriter, r *http.Request) {
	store := s.appStoreConnectorStore(w)
	if store == nil {
		return
	}
	items, err := store.List(r.URL.Query().Get("platform"))
	if err != nil {
		writeAssetSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// POST /api/asset-sources/appstore/connectors
func (s *Server) appStoreConnectorCreate(w http.ResponseWriter, r *http.Request) {
	s.saveAppStoreConnector(w, r, 0)
}

// PUT /api/asset-sources/appstore/connectors/{id}
func (s *Server) appStoreConnectorUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid connector id")
		return
	}
	s.saveAppStoreConnector(w, r, id)
}

func (s *Server) saveAppStoreConnector(w http.ResponseWriter, r *http.Request, id int64) {
	store := s.appStoreConnectorStore(w)
	if store == nil {
		return
	}
	var body struct {
		Platform string `json:"platform"`
		Name     string `json:"name"`
		BaseURL  string `json:"base_url"`
		APIKey   string `json:"api_key"`
		Enabled  bool   `json:"enabled"`
		Priority int    `json:"priority"`
	}
	if !decodeAssetSourceBody(w, r, &body) {
		return
	}
	item, err := store.Save(id, db.AppStoreConnectorInput{
		Platform:  body.Platform,
		Name:      body.Name,
		BaseURL:   body.BaseURL,
		APIKey:    body.APIKey,
		Enabled:   body.Enabled,
		Priority:  body.Priority,
		UpdatedBy: s.approver(r),
	})
	if err != nil {
		writeAssetSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// DELETE /api/asset-sources/appstore/connectors/{id}
func (s *Server) appStoreConnectorDelete(w http.ResponseWriter, r *http.Request) {
	store := s.appStoreConnectorStore(w)
	if store == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid connector id")
		return
	}
	if err := store.Delete(id); err != nil {
		writeAssetSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// POST /api/asset-sources/appstore/connectors/{id}/test
func (s *Server) appStoreConnectorTest(w http.ResponseWriter, r *http.Request) {
	store := s.appStoreConnectorStore(w)
	if store == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid connector id")
		return
	}
	connector, err := store.Credential(id)
	if err != nil {
		writeAssetSourceErr(w, err)
		return
	}
	s.runAppStoreConnectorTest(w, r, store, connector)
}

func (s *Server) runAppStoreConnectorTest(
	w http.ResponseWriter,
	r *http.Request,
	store *db.AppStoreConnectorStore,
	connector *db.AppStoreConnectorCredential,
) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var apps []appstore.App
	var total int
	var err error
	if connector.Platform == db.AppStorePlatformIOS &&
		(strings.TrimSpace(connector.BaseURL) == "" ||
			strings.TrimRight(strings.TrimSpace(connector.BaseURL), "/") == appstore.DefaultBaseURL) {
		apps, total, err = (appstore.Client{BaseURL: connector.BaseURL, NoCache: true}).Search(ctx, "apple", "US", 1)
	} else {
		apps, total, err = appstore.PartnerSearchWithOptions(
			ctx, connector.BaseURL, connector.APIKey, "test", "CN", connector.Platform, 1,
			appstore.PartnerOptions{},
		)
	}
	if err != nil {
		_ = store.SetTestResult(connector.ID, false, err.Error(), nil)
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	info := map[string]any{"total": total, "returned": len(apps)}
	_ = store.SetTestResult(connector.ID, true, "", info)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "total": total})
}

// GET /api/asset-sources/appstore/status
func (s *Server) appStoreStatus(w http.ResponseWriter, _ *http.Request) {
	store := s.assetSources(w)
	if store == nil {
		return
	}
	cfg, err := store.GetConfig(db.AssetSourceAppStoreKey)
	if err != nil {
		writeAssetSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

// PUT /api/asset-sources/appstore/config
func (s *Server) appStoreConfig(w http.ResponseWriter, r *http.Request) {
	store := s.assetSources(w)
	if store == nil {
		return
	}
	var body struct {
		Enabled bool   `json:"enabled"`
		BaseURL string `json:"base_url"`
		APIKey  string `json:"api_key"`
	}
	if !decodeAssetSourceBody(w, r, &body) {
		return
	}
	current, err := store.GetConfig(db.AssetSourceAppStoreKey)
	if err != nil {
		writeAssetSourceErr(w, err)
		return
	}
	cfg, err := store.SaveConfig(db.AssetSourceAppStoreKey, db.AssetSourceConfigInput{
		Enabled:         body.Enabled,
		BaseURL:         body.BaseURL,
		APIKey:          body.APIKey,
		CacheEnabled:    current.CacheEnabled,
		CacheTTLSeconds: current.CacheTTLSeconds,
		UpdatedBy:       s.approver(r),
	})
	if err != nil {
		writeAssetSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

// POST /api/asset-sources/appstore/test
func (s *Server) appStoreTest(w http.ResponseWriter, r *http.Request) {
	store := s.assetSources(w)
	if store == nil {
		return
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("connector_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid connector id")
			return
		}
		connectorStore := s.appStoreConnectorStore(w)
		if connectorStore == nil {
			return
		}
		connector, err := connectorStore.Credential(id)
		if err != nil {
			writeAssetSourceErr(w, err)
			return
		}
		s.runAppStoreConnectorTest(w, r, connectorStore, connector)
		return
	}
	_, apiKey, base, err := store.Credentials(db.AssetSourceAppStoreKey)
	if err != nil {
		writeAssetSourceErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	platform := normalizeAppPlatform(r.URL.Query().Get("platform"))
	if platform != "" && platform != "ios" {
		connectorStore := s.appStoreConnectorStore(w)
		if connectorStore == nil {
			return
		}
		if connector, pickErr := connectorStore.Pick(platform); pickErr == nil {
			s.runAppStoreConnectorTest(w, r, connectorStore, connector)
			return
		}
	}
	var apps []appstore.App
	var total int
	if platform == "" || platform == "ios" {
		apps, total, err = (appstore.Client{BaseURL: base, NoCache: true}).Search(ctx, "apple", "US", 1)
	} else {
		apps, total, err = appstore.PartnerSearchWithOptions(
			ctx, base, apiKey, "test", "CN", platform, 1, appstore.PartnerOptions{},
		)
	}
	if err != nil {
		_ = store.SetTestResult(db.AssetSourceAppStoreKey, false, err.Error(), nil)
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	info := map[string]any{"total": total, "returned": len(apps)}
	_ = store.SetTestResult(db.AssetSourceAppStoreKey, true, "", info)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "total": total})
}

type appStoreRow struct {
	appstore.App
	ICP            string                     `json:"icp,omitempty"`
	NetworkTargets []db.AppNetworkTargetInput `json:"network_targets,omitempty"`
}

// POST /api/asset-sources/appstore/search
//
// Searches the public App Store index. When import=true the same normalized
// rows are upserted into the selected company; the search is idempotent, so a
// preview followed by an import cannot create duplicate apps.
func (s *Server) appStoreSearch(w http.ResponseWriter, r *http.Request) {
	store := s.assetSources(w)
	if store == nil {
		return
	}
	var body struct {
		CompanyID         int64  `json:"company_id"`
		ConnectorID       int64  `json:"connector_id"`
		Term              string `json:"term"`
		Country           string `json:"country"`
		Platform          string `json:"platform"`
		Limit             int    `json:"limit"`
		Import            bool   `json:"import"`
		ConfirmAuthorized bool   `json:"confirm_authorized"`
	}
	if !decodeAssetSourceBody(w, r, &body) {
		return
	}
	if body.CompanyID <= 0 {
		writeErr(w, http.StatusBadRequest, "company_id is required")
		return
	}
	if body.Import && !body.ConfirmAuthorized {
		writeErr(w, http.StatusBadRequest, "confirm_authorized is required to import apps")
		return
	}
	_, apiKey, base, err := store.Credentials(db.AssetSourceAppStoreKey)
	if err != nil {
		writeAssetSourceErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	platform := normalizeAppPlatform(body.Platform)
	if platform == "" {
		platform = "ios"
	}
	if body.ConnectorID > 0 {
		connectorStore := s.appStoreConnectorStore(w)
		if connectorStore == nil {
			return
		}
		connector, err := connectorStore.Credential(body.ConnectorID)
		if err != nil {
			writeAssetSourceErr(w, err)
			return
		}
		if !connector.Enabled {
			writeErr(w, http.StatusBadRequest, "connector is disabled")
			return
		}
		platform = connector.Platform
		base = connector.BaseURL
		apiKey = connector.APIKey
	} else {
		connectorStore := s.appStoreConnectorStore(w)
		if connectorStore == nil {
			return
		}
		if connector, pickErr := connectorStore.Pick(platform); pickErr == nil {
			body.ConnectorID = connector.ID
			base = connector.BaseURL
			apiKey = connector.APIKey
		}
	}
	var apps []appstore.App
	var total int
	if platform == "ios" {
		apps, total, err = (appstore.Client{
			BaseURL:     base,
			MinInterval: 500 * time.Millisecond,
		}).Search(ctx, body.Term, body.Country, body.Limit)
	} else {
		if strings.TrimSpace(base) == "" {
			writeErr(w, http.StatusBadRequest, "configure an authorized connector for this platform first")
			return
		}
		apps, total, err = appstore.PartnerSearchWithOptions(
			ctx, base, apiKey, body.Term, body.Country, platform, body.Limit,
			appstore.PartnerOptions{MinInterval: time.Second, CacheTTL: 5 * time.Minute},
		)
	}
	if err != nil {
		if errors.Is(err, appstore.ErrInvalidQuery) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	for i := range apps {
		if strings.TrimSpace(apps[i].Platform) == "" {
			apps[i].Platform = platform
		}
	}
	rows := make([]appStoreRow, 0, len(apps))
	imported, skipped := 0, 0
	if body.Import {
		for _, app := range apps {
			assetID, err := s.assetStore().UpsertApp(db.UpsertAppReq{
				Name:        app.Name,
				BundleID:    app.BundleID,
				Category:    app.Category,
				Description: app.Description,
				CompanyID:   &body.CompanyID,
				Extra:       appExtra(app),
			})
			if err != nil {
				skipped++
				continue
			}
			if err := s.assetStore().RecordAssetProvenance(assetID, db.AssetProvenanceInput{
				SourceKind: db.AssetSourceAppStore,
				SourceRef:  "appstore",
				ExternalID: app.ExternalID,
				Metadata: map[string]any{
					"store_url":    app.StoreURL,
					"platform":     app.Platform,
					"connector_id": body.ConnectorID,
				},
			}); err != nil {
				skipped++
				continue
			}
			imported++
		}
	}
	for _, app := range apps {
		rows = append(rows, appStoreRow{App: app})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      rows,
		"total":      total,
		"imported":   imported,
		"skipped":    skipped,
		"company_id": body.CompanyID,
	})
}

// POST /api/asset-sources/appstore/import imports manually supplied app rows
// (Android packages, mini programs, or apps missing from the public index).
func (s *Server) appStoreImport(w http.ResponseWriter, r *http.Request) {
	if s.assetStore() == nil {
		writeErr(w, http.StatusServiceUnavailable, "asset store unavailable")
		return
	}
	var body struct {
		CompanyID         int64         `json:"company_id"`
		ConfirmAuthorized bool          `json:"confirm_authorized"`
		Rows              []appStoreRow `json:"rows"`
	}
	if !decodeAssetSourceBody(w, r, &body) {
		return
	}
	if body.CompanyID <= 0 || len(body.Rows) == 0 {
		writeErr(w, http.StatusBadRequest, "company_id and rows are required")
		return
	}
	if !body.ConfirmAuthorized {
		writeErr(w, http.StatusBadRequest, "confirm_authorized is required to import apps")
		return
	}
	if len(body.Rows) > 500 {
		writeErr(w, http.StatusBadRequest, "at most 500 app rows per import")
		return
	}
	imported, skipped := 0, 0
	mappedTargets := 0
	scanStore := s.scanStore()
	for _, row := range body.Rows {
		row.Platform = normalizeAppPlatform(row.Platform)
		if strings.TrimSpace(row.Name) == "" {
			skipped++
			continue
		}
		assetID, err := s.assetStore().UpsertApp(db.UpsertAppReq{
			Name:        row.Name,
			BundleID:    row.BundleID,
			Category:    row.Category,
			Description: row.Description,
			ICP:         row.ICP,
			CompanyID:   &body.CompanyID,
			Extra:       appExtra(row.App),
		})
		if err != nil {
			skipped++
			continue
		}
		_ = s.assetStore().RecordAssetProvenance(assetID, db.AssetProvenanceInput{
			SourceKind: db.AssetSourceAppStore,
			SourceRef:  "manual-app-import",
			ExternalID: row.ExternalID,
			Metadata:   map[string]any{"platform": row.Platform, "store_url": row.StoreURL},
		})
		if scanStore != nil && len(row.NetworkTargets) > 0 {
			targets, targetErr := scanStore.UpsertAppNetworkTargets(assetID, s.approver(r), row.NetworkTargets)
			if targetErr == nil {
				mappedTargets += len(targets)
			}
		}
		imported++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"imported": imported, "skipped": skipped, "mapped_targets": mappedTargets,
	})
}

func appExtra(app appstore.App) map[string]any {
	extra := map[string]any{
		"platform":    normalizeAppPlatform(app.Platform),
		"developer":   app.Developer,
		"version":     app.Version,
		"icon_url":    app.IconURL,
		"store_url":   app.StoreURL,
		"external_id": app.ExternalID,
	}
	for key, value := range extra {
		if strings.TrimSpace(value.(string)) == "" {
			delete(extra, key)
		}
	}
	return extra
}

func normalizeAppPlatform(platform string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "android":
		return "android"
	case "miniprogram", "mini_program", "wechat":
		return "miniprogram"
	case "harmony", "harmonyos":
		return "harmony"
	case "ios", "apple":
		return "ios"
	}
	return "ios"
}
