-- Evidence mutations invalidate derived snapshots; the next Planner refresh
-- recomputes them from current evidence.
CREATE OR REPLACE FUNCTION invalidate_asset_entry_scores_for_asset()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    target_asset_id BIGINT;
BEGIN
    IF TG_OP = 'DELETE' THEN
        target_asset_id := OLD.asset_id;
    ELSE
        target_asset_id := NEW.asset_id;
    END IF;

    UPDATE asset_entry_scores es
       SET score_status = 'stale'
      FROM asset_refs ar
     WHERE ar.id = es.asset_ref_id
       AND ar.plane = 'external'
       AND ar.local_id = target_asset_id;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS asset_http_details_invalidate_priority ON asset_http_details;
CREATE TRIGGER asset_http_details_invalidate_priority
AFTER INSERT OR UPDATE OR DELETE ON asset_http_details
FOR EACH ROW EXECUTE FUNCTION invalidate_asset_entry_scores_for_asset();

DROP TRIGGER IF EXISTS asset_services_invalidate_priority ON asset_services;
CREATE TRIGGER asset_services_invalidate_priority
AFTER INSERT OR UPDATE OR DELETE ON asset_services
FOR EACH ROW EXECUTE FUNCTION invalidate_asset_entry_scores_for_asset();

CREATE OR REPLACE FUNCTION invalidate_asset_entry_scores_for_asset_row()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE asset_entry_scores es
       SET score_status = 'stale'
      FROM asset_refs ar
     WHERE ar.id = es.asset_ref_id
       AND ar.plane = 'external'
       AND ar.local_id = CASE WHEN TG_OP = 'DELETE' THEN OLD.id ELSE NEW.id END;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS assets_invalidate_asset_entry_scores ON assets;
CREATE TRIGGER assets_invalidate_asset_entry_scores
AFTER UPDATE OF domain, root_domain, ip, url, service_type, service_name,
    service_product, service_version, service_cpe, open_ports, status_code,
    page_title, technologies, web_server, tls OR DELETE ON assets
FOR EACH ROW EXECUTE FUNCTION invalidate_asset_entry_scores_for_asset_row();

CREATE OR REPLACE FUNCTION invalidate_asset_entry_scores_for_finding()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    target_finding_id BIGINT;
    old_asset_ids JSONB := '[]'::jsonb;
    new_asset_ids JSONB := '[]'::jsonb;
BEGIN
    IF TG_OP = 'DELETE' THEN
        target_finding_id := OLD.id;
        old_asset_ids := OLD.asset_ids;
    ELSE
        target_finding_id := NEW.id;
        new_asset_ids := NEW.asset_ids;
        IF TG_OP = 'UPDATE' THEN old_asset_ids := OLD.asset_ids; END IF;
    END IF;

    UPDATE asset_entry_scores es
       SET score_status = 'stale'
      FROM asset_refs ar
     WHERE ar.id = es.asset_ref_id
       AND ar.plane = 'external'
       AND (
           ar.local_id IN (
               SELECT value::bigint
                 FROM jsonb_array_elements_text(
                     CASE WHEN jsonb_typeof(old_asset_ids) = 'array' THEN old_asset_ids ELSE '[]'::jsonb END
                 ) AS ids(value)
                WHERE value ~ '^[0-9]+$'
           )
           OR ar.local_id IN (
               SELECT value::bigint
                 FROM jsonb_array_elements_text(
                     CASE WHEN jsonb_typeof(new_asset_ids) = 'array' THEN new_asset_ids ELSE '[]'::jsonb END
                 ) AS ids(value)
                WHERE value ~ '^[0-9]+$'
           )
           OR EXISTS (
               SELECT 1 FROM finding_asset_refs far
                WHERE far.finding_id = target_finding_id
                  AND far.asset_ref_id = ar.id
           )
       );
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS findings_invalidate_asset_entry_scores ON findings;
CREATE TRIGGER findings_invalidate_asset_entry_scores
AFTER INSERT OR UPDATE OR DELETE ON findings
FOR EACH ROW EXECUTE FUNCTION invalidate_asset_entry_scores_for_finding();

CREATE OR REPLACE FUNCTION invalidate_asset_entry_scores_for_finding_ref()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    target_ref_id BIGINT;
BEGIN
    IF TG_OP = 'DELETE' THEN
        target_ref_id := OLD.asset_ref_id;
    ELSE
        target_ref_id := NEW.asset_ref_id;
    END IF;
    UPDATE asset_entry_scores SET score_status='stale' WHERE asset_ref_id=target_ref_id;
    IF TG_OP = 'UPDATE' AND OLD.asset_ref_id <> NEW.asset_ref_id THEN
        UPDATE asset_entry_scores SET score_status='stale' WHERE asset_ref_id=OLD.asset_ref_id;
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS finding_asset_refs_invalidate_asset_entry_scores ON finding_asset_refs;
CREATE TRIGGER finding_asset_refs_invalidate_asset_entry_scores
AFTER INSERT OR UPDATE OR DELETE ON finding_asset_refs
FOR EACH ROW EXECUTE FUNCTION invalidate_asset_entry_scores_for_finding_ref();

CREATE OR REPLACE FUNCTION invalidate_asset_entry_scores_for_candidate_key(candidate_key TEXT, candidate_job_id BIGINT)
RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF NULLIF(btrim(candidate_key), '') IS NULL THEN RETURN; END IF;
    UPDATE asset_entry_scores es
       SET score_status = 'stale'
      FROM asset_refs ar
      JOIN assets a ON a.id = ar.local_id
      JOIN scan_jobs j ON j.company_id IS NOT DISTINCT FROM a.company_id
     WHERE ar.id = es.asset_ref_id
       AND ar.plane = 'external'
       AND j.id = candidate_job_id
       AND (
           lower(rtrim(candidate_key, '/')) IN (
               lower(rtrim(COALESCE(a.domain,''),'/')),
               lower(rtrim(COALESCE(a.ip,''),'/')),
               lower(rtrim(COALESCE(a.url,''),'/')),
               lower(COALESCE(substring(a.url from '^[A-Za-z]+://([^/:?#]+)'),''))
           )
           OR EXISTS (
               SELECT 1 FROM asset_services svc
                WHERE svc.asset_id = a.id
                  AND lower(rtrim(candidate_key,'/')) = lower(
                      CASE WHEN position(':' in COALESCE(NULLIF(svc.ip,''),NULLIF(a.ip,''),a.domain,'')) > 0
                           THEN '['||COALESCE(NULLIF(svc.ip,''),NULLIF(a.ip,''),a.domain,'')||']:'
                           ELSE COALESCE(NULLIF(svc.ip,''),NULLIF(a.ip,''),a.domain,'')||':' END
                      ||svc.port||'/'||svc.protocol
                  )
           )
       );
END;
$$;

CREATE OR REPLACE FUNCTION scan_candidates_invalidate_asset_entry_scores()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'INSERT' THEN
        PERFORM invalidate_asset_entry_scores_for_candidate_key(OLD.asset_key, OLD.job_id);
    END IF;
    IF TG_OP <> 'DELETE' THEN
        PERFORM invalidate_asset_entry_scores_for_candidate_key(NEW.asset_key, NEW.job_id);
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS scan_candidates_invalidate_asset_entry_scores ON scan_candidates;
CREATE TRIGGER scan_candidates_invalidate_asset_entry_scores
AFTER INSERT OR UPDATE OR DELETE ON scan_candidates
FOR EACH ROW EXECUTE FUNCTION scan_candidates_invalidate_asset_entry_scores();

-- Risk intelligence contributes to network-service entry scores. CVE detail,
-- CPE applicability, and matched asset changes must invalidate both the old
-- and new asset snapshots so a refresh cannot keep stale threat signals.
CREATE OR REPLACE FUNCTION invalidate_asset_entry_scores_for_risk_intel()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    old_asset_ids BIGINT[] := '{}';
    new_asset_ids BIGINT[] := '{}';
BEGIN
    IF TG_OP <> 'INSERT' THEN
        old_asset_ids := COALESCE(OLD.matched_assets, '{}');
    END IF;
    IF TG_OP <> 'DELETE' THEN
        new_asset_ids := COALESCE(NEW.matched_assets, '{}');
    END IF;

    UPDATE asset_entry_scores es
       SET score_status = 'stale'
      FROM asset_refs ar
     WHERE ar.id = es.asset_ref_id
       AND ar.plane = 'external'
       AND ar.local_id = ANY(old_asset_ids || new_asset_ids);

    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS risk_intel_cves_invalidate_asset_entry_scores ON risk_intel_cves;
CREATE TRIGGER risk_intel_cves_invalidate_asset_entry_scores
AFTER INSERT OR UPDATE OR DELETE ON risk_intel_cves
FOR EACH ROW EXECUTE FUNCTION invalidate_asset_entry_scores_for_risk_intel();
