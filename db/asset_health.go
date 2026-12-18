package db

import "context"

// AssetHealth is the operational snapshot shown on the asset overview tab.
// Counts are company-scoped; artifact storage and stale-job numbers are global
// because the scan plane is shared.
type AssetHealth struct {
	HTTPTotal             int64 `json:"http_total"`
	StatusCovered         int64 `json:"status_covered"`
	TitleCovered          int64 `json:"title_covered"`
	FaviconCovered        int64 `json:"favicon_covered"`
	ScreenshotCovered     int64 `json:"screenshot_covered"`
	ScreenshotPending     int64 `json:"screenshot_pending"`
	ScreenshotSkipped     int64 `json:"screenshot_skipped"`
	ProbePending          int64 `json:"probe_pending"`
	ProbeBackoff          int64 `json:"probe_backoff"`
	InvalidScreenshotRefs int64 `json:"invalid_screenshot_refs"`
	StaleScreenshotJobs   int64 `json:"stale_screenshot_jobs"`
	ScreenshotArtifacts   int64 `json:"screenshot_artifacts"`
	ScreenshotZeroBytes   int64 `json:"screenshot_zero_bytes"`
	ScreenshotBytes       int64 `json:"screenshot_bytes"`
	StructuredTotal       int64 `json:"structured_total"`
	StructuredCovered     int64 `json:"structured_covered"`
	HTTPDetailTotal       int64 `json:"http_detail_total"`
	HTTPDetailCovered     int64 `json:"http_detail_covered"`
	DNSTotal              int64 `json:"dns_total"`
	DNSCovered            int64 `json:"dns_covered"`
	CertificateTotal      int64 `json:"certificate_total"`
	CertificateCovered    int64 `json:"certificate_covered"`
	ServiceTotal          int64 `json:"service_total"`
	ServiceCovered        int64 `json:"service_covered"`
	IdentityTotal         int64 `json:"identity_total"`
	IdentityCovered       int64 `json:"identity_covered"`
	RelationshipTotal     int64 `json:"relationship_total"`
	RelationshipCovered   int64 `json:"relationship_covered"`
}

// Health aggregates asset completeness and queue health.
func (s *AssetStore) Health(ctx context.Context, companyID int64, unassigned bool) (*AssetHealth, error) {
	out := &AssetHealth{}
	err := s.db.QueryRowContext(ctx, `
WITH scoped AS (
    SELECT a.*,
           EXISTS (
               SELECT 1 FROM tasks t
               WHERE t.id = ANY(COALESCE(a.task_ids, '{}'::bigint[]))
                 AND t.deleted_at IS NULL
           ) AS has_live_task
    FROM assets a
    WHERE COALESCE(a.quality,'ok')='ok'
      AND ($1::bigint = 0 OR a.company_id = $1)
      AND (NOT $2::boolean OR a.company_id IS NULL)
)
SELECT
    count(*) FILTER (WHERE type='service' AND service_type='http'),
    count(*) FILTER (WHERE type='service' AND service_type='http' AND status_code IS NOT NULL),
    count(*) FILTER (WHERE type='service' AND service_type='http' AND COALESCE(page_title,'')<>''),
    count(*) FILTER (WHERE type='service' AND service_type='http' AND COALESCE(favicon_mmh3,'')<>''),
    count(*) FILTER (WHERE type='service' AND service_type='http' AND screenshot_artifact_id IS NOT NULL),
    count(*) FILTER (WHERE type='service' AND service_type='http'
        AND screenshot_artifact_id IS NULL
        AND COALESCE(screenshot_skip_reason,'')=''
        AND COALESCE(status_code,0)<>204
        AND NOT (screenshot_attempts>=3 AND COALESCE(status_code,0) NOT BETWEEN 200 AND 299)),
    count(*) FILTER (WHERE type='service' AND service_type='http'
        AND (COALESCE(screenshot_skip_reason,'')<>''
             OR (screenshot_attempts>=3 AND COALESCE(status_code,0) NOT BETWEEN 200 AND 299))),
    count(*) FILTER (WHERE type IN ('app','service','endpoint')
        AND COALESCE(url,'') ~* '^https?://'
        AND has_live_task
        AND (
            status_code IS NULL
            OR NOT EXISTS (SELECT 1 FROM asset_http_details h WHERE h.asset_id=scoped.id)
        )),
    count(*) FILTER (WHERE type IN ('app','service','endpoint')
        AND COALESCE(url,'') ~* '^https?://'
        AND has_live_task
        AND probe_attempts >= 3
        AND (
            status_code IS NULL
            OR NOT EXISTS (SELECT 1 FROM asset_http_details h WHERE h.asset_id=scoped.id)
        )),
    count(*) FILTER (WHERE screenshot_artifact_id IS NOT NULL
        AND NOT EXISTS (
            SELECT 1 FROM scan_artifacts sa
            WHERE sa.id=scoped.screenshot_artifact_id AND sa.size_bytes>0
        )),
    count(*),
    count(*) FILTER (WHERE
        EXISTS (SELECT 1 FROM asset_http_details h WHERE h.asset_id=scoped.id)
        OR EXISTS (SELECT 1 FROM asset_dns_records d WHERE d.asset_id=scoped.id)
        OR EXISTS (SELECT 1 FROM asset_certificates c WHERE c.asset_id=scoped.id)
        OR EXISTS (SELECT 1 FROM asset_services s WHERE s.asset_id=scoped.id)
        OR EXISTS (SELECT 1 FROM asset_identities i WHERE i.asset_id=scoped.id)
        OR EXISTS (SELECT 1 FROM asset_relationships r
                   WHERE r.from_asset_id=scoped.id OR r.to_asset_id=scoped.id)),
    count(*) FILTER (WHERE type IN ('app','service','endpoint')
        AND COALESCE(url,'') ~* '^https?://'),
    count(*) FILTER (WHERE type IN ('app','service','endpoint')
        AND COALESCE(url,'') ~* '^https?://'
        AND EXISTS (SELECT 1 FROM asset_http_details h WHERE h.asset_id=scoped.id)),
    count(*) FILTER (WHERE COALESCE(domain,'')<>''
        OR COALESCE(root_domain,'')<>''
        OR COALESCE(url,'') ~* '^https?://'),
    count(*) FILTER (WHERE (COALESCE(domain,'')<>''
        OR COALESCE(root_domain,'')<>''
        OR COALESCE(url,'') ~* '^https?://')
        AND EXISTS (SELECT 1 FROM asset_dns_records d WHERE d.asset_id=scoped.id)),
    count(*) FILTER (WHERE COALESCE(url,'') ~* '^https?://'),
    count(*) FILTER (WHERE COALESCE(url,'') ~* '^https?://'
        AND EXISTS (SELECT 1 FROM asset_certificates c WHERE c.asset_id=scoped.id)),
    count(*) FILTER (WHERE type IN ('ip','service','endpoint')),
    count(*) FILTER (WHERE type IN ('ip','service','endpoint')
        AND EXISTS (SELECT 1 FROM asset_services s WHERE s.asset_id=scoped.id)),
    count(*) FILTER (WHERE type IN ('ip','root_domain','subdomain')),
    count(*) FILTER (WHERE type IN ('ip','root_domain','subdomain')
        AND EXISTS (SELECT 1 FROM asset_identities i WHERE i.asset_id=scoped.id)),
    count(*) FILTER (WHERE COALESCE(domain,'')<>'' OR COALESCE(url,'')<>''),
    count(*) FILTER (WHERE (COALESCE(domain,'')<>'' OR COALESCE(url,'')<>'')
        AND EXISTS (SELECT 1 FROM asset_relationships r
                    WHERE r.from_asset_id=scoped.id OR r.to_asset_id=scoped.id))
FROM scoped`, companyID, unassigned).Scan(
		&out.HTTPTotal, &out.StatusCovered, &out.TitleCovered, &out.FaviconCovered,
		&out.ScreenshotCovered, &out.ScreenshotPending, &out.ScreenshotSkipped,
		&out.ProbePending, &out.ProbeBackoff, &out.InvalidScreenshotRefs,
		&out.StructuredTotal, &out.StructuredCovered,
		&out.HTTPDetailTotal, &out.HTTPDetailCovered,
		&out.DNSTotal, &out.DNSCovered,
		&out.CertificateTotal, &out.CertificateCovered,
		&out.ServiceTotal, &out.ServiceCovered,
		&out.IdentityTotal, &out.IdentityCovered,
		&out.RelationshipTotal, &out.RelationshipCovered,
	)
	if err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx, `
SELECT count(*), COALESCE(sum(size_bytes),0), count(*) FILTER (WHERE size_bytes=0)
FROM scan_artifacts WHERE kind='screenshot'`).Scan(
		&out.ScreenshotArtifacts, &out.ScreenshotBytes, &out.ScreenshotZeroBytes,
	); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx, `
SELECT count(*)
FROM scan_jobs j
JOIN scan_profiles p ON p.id=j.profile_id
WHERE p.name='http-screenshot'
  AND j.status IN ('queued','running')
  AND COALESCE(j.started_at,j.created_at) < now() - interval '1 hour'
  AND ($1::bigint = 0 OR j.company_id = $1)`, companyID).Scan(&out.StaleScreenshotJobs); err != nil {
		return nil, err
	}
	return out, nil
}
