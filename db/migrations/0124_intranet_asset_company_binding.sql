-- Intranet assets always belong to one real company.
--
-- Private addresses and single-label hostnames overlap across companies.
-- The unassigned owner scope remains valid for external assets without a
-- company, but must never become an implicit shared intranet pool. Existing
-- unassigned intranet data cannot be assigned safely by guessing, so the
-- migration stops with an actionable error instead of silently merging it.

DO $$
DECLARE
    table_name TEXT;
    has_unassigned BOOLEAN;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'network_scopes', 'ad_forests', 'ad_domains',
        'intranet_hosts', 'intranet_host_addresses', 'host_directory_bindings',
        'intranet_identities', 'intranet_services', 'intranet_apps',
        'intranet_endpoints', 'intranet_nat_views',
        'ad_acl_entries', 'adcs_authorities', 'adcs_templates', 'ad_ous', 'ad_gpos'
    ]
    LOOP
        EXECUTE format($sql$
            SELECT EXISTS (
                SELECT 1
                FROM %I t
                JOIN asset_owner_scopes s ON s.id = t.owner_scope_id
                WHERE s.kind <> 'company'
            )
        $sql$, table_name) INTO has_unassigned;
        IF has_unassigned THEN
            RAISE EXCEPTION
                'cannot enforce intranet company binding: table % contains rows without a company; assign them explicitly before retrying',
                table_name
                USING ERRCODE = '23514';
        END IF;
    END LOOP;

    IF EXISTS (
        SELECT 1
        FROM asset_refs r
        JOIN asset_owner_scopes s ON s.id = r.owner_scope_id
        WHERE r.plane = 'intranet' AND s.kind <> 'company'
    ) THEN
        RAISE EXCEPTION
            'cannot enforce intranet company binding: asset_refs contains intranet rows without a company; assign them explicitly before retrying'
            USING ERRCODE = '23514';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM asset_plane_sources src
        JOIN asset_owner_scopes s ON s.id = src.owner_scope_id
        WHERE src.plane = 'intranet' AND s.kind <> 'company'
    ) THEN
        RAISE EXCEPTION
            'cannot enforce intranet company binding: asset_plane_sources contains intranet sources without a company; assign them explicitly before retrying'
            USING ERRCODE = '23514';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM asset_observations o
        JOIN asset_refs r ON r.id = o.asset_ref_id
        JOIN asset_owner_scopes s ON s.id = o.owner_scope_id
        WHERE r.plane = 'intranet' AND s.kind <> 'company'
    ) THEN
        RAISE EXCEPTION
            'cannot enforce intranet company binding: asset_observations contains intranet observations without a company; assign them explicitly before retrying'
            USING ERRCODE = '23514';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM asset_relations rel
        JOIN asset_refs fr ON fr.id = rel.from_ref_id
        JOIN asset_refs tr ON tr.id = rel.to_ref_id
        JOIN asset_owner_scopes s ON s.id = rel.owner_scope_id
        WHERE (fr.plane = 'intranet' OR tr.plane = 'intranet') AND s.kind <> 'company'
    ) THEN
        RAISE EXCEPTION
            'cannot enforce intranet company binding: asset_relations contains intranet relations without a company; assign them explicitly before retrying'
            USING ERRCODE = '23514';
    END IF;
END $$;

CREATE OR REPLACE FUNCTION require_company_for_intranet_asset() RETURNS TRIGGER AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM asset_owner_scopes
        WHERE id = NEW.owner_scope_id AND kind = 'company'
    ) THEN
        RAISE EXCEPTION 'intranet assets must be assigned to a company'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION require_company_for_intranet_ref() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.plane = 'intranet' AND NOT EXISTS (
        SELECT 1 FROM asset_owner_scopes
        WHERE id = NEW.owner_scope_id AND kind = 'company'
    ) THEN
        RAISE EXCEPTION 'intranet assets must be assigned to a company'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION require_company_for_intranet_source() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.plane = 'intranet' AND NOT EXISTS (
        SELECT 1 FROM asset_owner_scopes
        WHERE id = NEW.owner_scope_id AND kind = 'company'
    ) THEN
        RAISE EXCEPTION 'intranet assets must be assigned to a company'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION require_company_for_intranet_observation() RETURNS TRIGGER AS $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM asset_refs WHERE id = NEW.asset_ref_id AND plane = 'intranet'
    ) AND NOT EXISTS (
        SELECT 1 FROM asset_owner_scopes
        WHERE id = NEW.owner_scope_id AND kind = 'company'
    ) THEN
        RAISE EXCEPTION 'intranet assets must be assigned to a company'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION require_company_for_intranet_relation() RETURNS TRIGGER AS $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM asset_refs
        WHERE id IN (NEW.from_ref_id, NEW.to_ref_id) AND plane = 'intranet'
    ) AND NOT EXISTS (
        SELECT 1 FROM asset_owner_scopes
        WHERE id = NEW.owner_scope_id AND kind = 'company'
    ) THEN
        RAISE EXCEPTION 'intranet assets must be assigned to a company'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DO $$
DECLARE
    table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'network_scopes', 'ad_forests', 'ad_domains',
        'intranet_hosts', 'intranet_host_addresses', 'host_directory_bindings',
        'intranet_identities', 'intranet_services', 'intranet_apps',
        'intranet_endpoints', 'intranet_nat_views',
        'ad_acl_entries', 'adcs_authorities', 'adcs_templates', 'ad_ous', 'ad_gpos'
    ]
    LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS trg_%I_company_binding ON %I', table_name, table_name);
        EXECUTE format(
            'CREATE TRIGGER trg_%I_company_binding BEFORE INSERT OR UPDATE OF owner_scope_id ON %I FOR EACH ROW EXECUTE FUNCTION require_company_for_intranet_asset()',
            table_name, table_name);
    END LOOP;
END $$;

DROP TRIGGER IF EXISTS trg_asset_refs_intranet_company_binding ON asset_refs;
CREATE TRIGGER trg_asset_refs_intranet_company_binding
    BEFORE INSERT OR UPDATE OF owner_scope_id, plane ON asset_refs
    FOR EACH ROW EXECUTE FUNCTION require_company_for_intranet_ref();

DROP TRIGGER IF EXISTS trg_asset_plane_sources_intranet_company_binding ON asset_plane_sources;
CREATE TRIGGER trg_asset_plane_sources_intranet_company_binding
    BEFORE INSERT OR UPDATE OF owner_scope_id, plane ON asset_plane_sources
    FOR EACH ROW EXECUTE FUNCTION require_company_for_intranet_source();

DROP TRIGGER IF EXISTS trg_asset_observations_intranet_company_binding ON asset_observations;
CREATE TRIGGER trg_asset_observations_intranet_company_binding
    BEFORE INSERT OR UPDATE OF owner_scope_id, asset_ref_id ON asset_observations
    FOR EACH ROW EXECUTE FUNCTION require_company_for_intranet_observation();

DROP TRIGGER IF EXISTS trg_asset_relations_intranet_company_binding ON asset_relations;
CREATE TRIGGER trg_asset_relations_intranet_company_binding
    BEFORE INSERT OR UPDATE OF owner_scope_id, from_ref_id, to_ref_id ON asset_relations
    FOR EACH ROW EXECUTE FUNCTION require_company_for_intranet_relation();
