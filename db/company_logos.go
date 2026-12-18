package db

import (
	"database/sql"
	"fmt"
	"net/url"
	"strings"
)

// MaxCompanyLogoBytes bounds an uploaded company logo before it is persisted.
const MaxCompanyLogoBytes = 512 << 10

// CompanyLogoBlob is an uploaded logo stored with the company row.
type CompanyLogoBlob struct {
	ContentType string
	Data        []byte
}

// EnrichCompanyLogo fills the display URL and source without persisting the
// automatically discovered favicon. companies.logo remains the custom override.
func (s *CompanyStore) EnrichCompanyLogo(c *Company) error {
	if c == nil {
		return nil
	}
	uploaded, err := s.companyLogoUploaded(c.ID)
	if err != nil {
		return err
	}
	c.LogoURL = ""
	c.LogoSource = "default"
	c.AutoLogoURL = ""
	switch {
	case c.Logo != nil && strings.TrimSpace(*c.Logo) != "":
		c.LogoSource = "custom"
	case uploaded:
		c.LogoSource = "custom"
	default:
		auto, err := s.AutoCompanyLogoURL(c.ID)
		if err != nil {
			return err
		}
		if auto != "" {
			c.AutoLogoURL = auto
			c.LogoSource = "auto"
		}
	}
	if c.LogoSource != "default" {
		c.LogoURL = fmt.Sprintf("/api/companies/%d/logo?v=%s", c.ID, url.QueryEscape(c.UpdatedAt))
	}
	return nil
}

func (s *CompanyStore) companyLogoUploaded(companyID int64) (bool, error) {
	var uploaded bool
	err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM company_logos WHERE company_id = $1)`, companyID).Scan(&uploaded)
	return uploaded, err
}

// AutoCompanyLogoURL selects the most relevant favicon from the company's
// assets, then falls back to its primary domain scope rule.
func (s *CompanyStore) AutoCompanyLogoURL(companyID int64) (string, error) {
	var candidate string
	err := s.db.QueryRow(`
SELECT candidate
FROM (
    SELECT COALESCE(
               NULLIF(CASE WHEN a.favicon_url ~ '^https?://' THEN a.favicon_url END, ''),
               CASE WHEN a.url ~ '^https?://'
                    THEN substring(a.url from '^(https?://[^/]+)') || '/favicon.ico'
               END
           ) AS candidate,
           CASE WHEN a.type = 'root_domain' THEN 0 ELSE 1 END AS type_rank,
           CASE WHEN a.favicon_url ~ '^https?://' THEN 0 ELSE 1 END AS icon_rank,
           a.id
    FROM assets a
    WHERE a.company_id = $1
      AND COALESCE(a.quality, 'ok') = 'ok'
      AND (a.favicon_url ~ '^https?://' OR a.url ~ '^https?://')

    UNION ALL

    SELECT 'https://' || regexp_replace(s.domain, '^\*\.', '') || '/favicon.ico',
           2, 2, s.id
    FROM company_scope s
    WHERE s.company_id = $1
      AND s.approved_by_operator
      AND s.kind = 'domain'
      AND COALESCE(s.domain, '') <> ''
) candidates
WHERE COALESCE(candidate, '') <> ''
ORDER BY type_rank, icon_rank, id
LIMIT 1`, companyID).Scan(&candidate)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return candidate, err
}

// GetCompanyLogoBlob returns the uploaded logo, or nil when none exists.
func (s *CompanyStore) GetCompanyLogoBlob(companyID int64) (*CompanyLogoBlob, error) {
	blob := &CompanyLogoBlob{}
	err := s.db.QueryRow(`
SELECT content_type, bytes
FROM company_logos
WHERE company_id = $1`, companyID).Scan(&blob.ContentType, &blob.Data)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return blob, nil
}

// SetCompanyLogoURL stores a custom external image URL and clears an uploaded
// image so exactly one custom source is active.
func (s *CompanyStore) SetCompanyLogoURL(companyID int64, logo string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	res, err := tx.Exec(`UPDATE companies SET logo = $2, updated_at = now() WHERE id = $1`, companyID, logo)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrCompanyNotFound
	}
	if _, err := tx.Exec(`DELETE FROM company_logos WHERE company_id = $1`, companyID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetCompanyLogoBlob stores an uploaded image as the custom logo.
func (s *CompanyStore) SetCompanyLogoBlob(companyID int64, contentType string, data []byte) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	res, err := tx.Exec(`UPDATE companies SET logo = NULL, updated_at = now() WHERE id = $1`, companyID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrCompanyNotFound
	}
	if _, err := tx.Exec(`
INSERT INTO company_logos(company_id, content_type, bytes, updated_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (company_id) DO UPDATE SET
    content_type = EXCLUDED.content_type,
    bytes = EXCLUDED.bytes,
    updated_at = now()`, companyID, contentType, data); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetCompanyLogo removes custom overrides and returns to automatic discovery.
func (s *CompanyStore) ResetCompanyLogo(companyID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	res, err := tx.Exec(`UPDATE companies SET logo = NULL, updated_at = now() WHERE id = $1`, companyID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrCompanyNotFound
	}
	if _, err := tx.Exec(`DELETE FROM company_logos WHERE company_id = $1`, companyID); err != nil {
		return err
	}
	return tx.Commit()
}
