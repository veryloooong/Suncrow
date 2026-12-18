package db

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/LCUstiEcho/suncrow/scan/ingest"
)

//go:embed fingerprints/scopesentry_fingerprints.json.gz
var fingerprintPackFiles embed.FS

const (
	scopesentryFingerprintSource  = "scopesentry-bundled"
	scopesentryFingerprintSetting = "web_fingerprint_scopesentry_version"
)

type fingerprintExpressionPack struct {
	Source         string                      `json:"source"`
	SourceURL      string                      `json:"source_url"`
	License        string                      `json:"license"`
	Package        string                      `json:"package"`
	Version        string                      `json:"version"`
	UpstreamCommit string                      `json:"upstream_commit"`
	Rules          []fingerprintExpressionSeed `json:"rules"`
}

type fingerprintExpressionSeed struct {
	FingerprintID  string                `json:"fingerprint_id"`
	Name           string                `json:"name"`
	Technology     string                `json:"technology"`
	Category       string                `json:"category"`
	ParentCategory string                `json:"parent_category"`
	Company        string                `json:"company"`
	Expression     fingerprintExpression `json:"expression"`
}

type fingerprintExpression struct {
	Roots []fingerprintExprNode `json:"roots"`
}

// fingerprintExprNode is either a logic group (AND/OR with Conditions) or a
// leaf condition (Location/MatchType/Pattern).
type fingerprintExprNode struct {
	Logic      string                `json:"logic,omitempty"`
	Conditions []fingerprintExprNode `json:"conditions,omitempty"`
	Location   string                `json:"location,omitempty"`
	MatchType  string                `json:"match_type,omitempty"`
	Pattern    string                `json:"pattern,omitempty"`

	patternLower string
}

// WebFingerprintExpressionRule is one loaded bundled rule. Anchors are required
// positive strings. Rules without a safe anchor are quarantined because a
// negative-only or otherwise ambiguous expression can otherwise match every
// asset. This also keeps a 6.8k-rule pack cheap to evaluate per asset.
type WebFingerprintExpressionRule struct {
	ID            int64
	FingerprintID string
	Technology    string
	Roots         []fingerprintExprNode
	Anchors       []string
}

// WebFingerprintExpressionPackage summarizes a bundled pack for the UI.
type WebFingerprintExpressionPackage struct {
	Source         string `json:"source"`
	SourceURL      string `json:"source_url"`
	License        string `json:"license"`
	Package        string `json:"package"`
	PackageVersion string `json:"package_version"`
	Count          int    `json:"count"`
}

// WebFingerprintExpressionRuleView is the read-only list shape used by the
// fingerprint page. The full expression tree stays server-side; Summary is a
// compact human-readable description of its conditions.
type WebFingerprintExpressionRuleView struct {
	ID             int64  `json:"id"`
	FingerprintID  string `json:"fingerprint_id"`
	Name           string `json:"name"`
	Technology     string `json:"technology"`
	Category       string `json:"category"`
	ParentCategory string `json:"parent_category"`
	Company        string `json:"company"`
	Summary        string `json:"summary"`
	Source         string `json:"source"`
	SourceURL      string `json:"source_url"`
	License        string `json:"license"`
	Package        string `json:"package"`
	PackageVersion string `json:"package_version"`
}

type WebFingerprintExpressionFacet struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type WebFingerprintExpressionFacets struct {
	Categories []WebFingerprintExpressionFacet `json:"categories"`
	Companies  []WebFingerprintExpressionFacet `json:"companies"`
}

func readBundledFingerprintPack() (*fingerprintExpressionPack, error) {
	raw, err := fingerprintPackFiles.ReadFile("fingerprints/scopesentry_fingerprints.json.gz")
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	body, err := io.ReadAll(io.LimitReader(zr, 32<<20))
	if err != nil {
		return nil, err
	}
	var pack fingerprintExpressionPack
	if err := json.Unmarshal(body, &pack); err != nil {
		return nil, err
	}
	if pack.Source != scopesentryFingerprintSource || pack.Version == "" || len(pack.Rules) == 0 {
		return nil, fmt.Errorf("%w: bundled fingerprint pack metadata is invalid", ErrWebFingerprintInvalid)
	}
	return &pack, nil
}

// seedBundledScopeSentryFingerprints installs the expression pack once per
// upstream version. A version change replaces the previous pack instead of
// layering two copies on top of each other.
func (d *DB) seedBundledScopeSentryFingerprints() error {
	// Partial migration sets used by compatibility tests may not have created
	// the expression table yet. Do not record a seed version until it exists.
	exists, err := d.tableExists("web_fingerprint_expression_rules")
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	pack, err := readBundledFingerprintPack()
	if err != nil {
		return err
	}
	if v, _, _ := d.GetSetting(scopesentryFingerprintSetting); v == pack.Version {
		return nil
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`
DELETE FROM web_fingerprint_expression_rules
WHERE source=$1 AND package_version<>$2`, pack.Source, pack.Version); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
INSERT INTO web_fingerprint_expression_rules(
    fingerprint_id, name, technology, category, parent_category, company,
    expression, enabled, priority, source, source_url, license, package, package_version
) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,true,100,$8,$9,$10,$11,$12)
ON CONFLICT (source, fingerprint_id) DO UPDATE
SET name=EXCLUDED.name, technology=EXCLUDED.technology, category=EXCLUDED.category,
    parent_category=EXCLUDED.parent_category, company=EXCLUDED.company,
    expression=EXCLUDED.expression, package_version=EXCLUDED.package_version,
    updated_at=now()`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, rule := range pack.Rules {
		body, err := json.Marshal(rule.Expression)
		if err != nil {
			return err
		}
		if _, err := stmt.Exec(rule.FingerprintID, rule.Name, rule.Technology,
			rule.Category, rule.ParentCategory, rule.Company, string(body),
			pack.Source, pack.SourceURL, pack.License, pack.Package, pack.Version); err != nil {
			return fmt.Errorf("fingerprint %s: %w", rule.FingerprintID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return d.SetSetting(scopesentryFingerprintSetting, pack.Version)
}

func (d *DB) ListWebFingerprintExpressionRules() ([]WebFingerprintExpressionRule, error) {
	rows, err := d.Query(`
SELECT id, fingerprint_id, technology, expression
FROM web_fingerprint_expression_rules
WHERE enabled
ORDER BY priority DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WebFingerprintExpressionRule{}
	for rows.Next() {
		var (
			rule WebFingerprintExpressionRule
			raw  []byte
		)
		if err := rows.Scan(&rule.ID, &rule.FingerprintID, &rule.Technology, &raw); err != nil {
			return nil, err
		}
		var expr fingerprintExpression
		if err := json.Unmarshal(raw, &expr); err != nil {
			continue
		}
		if !compileExpression(&expr) {
			continue
		}
		rule.Roots = expr.Roots
		rule.Anchors = expressionAnchors(expr.Roots)
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (d *DB) ListWebFingerprintExpressionPackages() ([]WebFingerprintExpressionPackage, error) {
	rows, err := d.Query(`
SELECT source, source_url, license, package, package_version, count(*)
FROM web_fingerprint_expression_rules
GROUP BY source, source_url, license, package, package_version
ORDER BY package, package_version DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WebFingerprintExpressionPackage{}
	for rows.Next() {
		var p WebFingerprintExpressionPackage
		if err := rows.Scan(&p.Source, &p.SourceURL, &p.License, &p.Package, &p.PackageVersion, &p.Count); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListWebFingerprintExpressionRulesPage returns a searchable, filterable,
// paginated view of the bundled pack. It is read-only: operators inspect the
// pack but cannot edit individual generated rules.
func (d *DB) ListWebFingerprintExpressionRulesPage(
	query, category, company string, limit, offset int,
) ([]WebFingerprintExpressionRuleView, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	whereParts := []string{"enabled"}
	args := []any{}
	addArg := func(value any) string {
		args = append(args, value)
		return "$" + strconv.Itoa(len(args))
	}
	if q := strings.TrimSpace(query); q != "" {
		pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
		placeholder := addArg(pattern)
		whereParts = append(whereParts, fmt.Sprintf(
			`(name ILIKE %s ESCAPE '\' OR technology ILIKE %s ESCAPE '\'
       OR company ILIKE %s ESCAPE '\' OR category ILIKE %s ESCAPE '\'
       OR parent_category ILIKE %s ESCAPE '\')`,
			placeholder, placeholder, placeholder, placeholder, placeholder))
	}
	if value := strings.TrimSpace(category); value != "" {
		placeholder := addArg(value)
		whereParts = append(whereParts, fmt.Sprintf(
			"COALESCE(NULLIF(parent_category, ''), NULLIF(category, '')) = %s", placeholder))
	}
	if value := strings.TrimSpace(company); value != "" {
		placeholder := addArg(value)
		whereParts = append(whereParts, fmt.Sprintf("company = %s", placeholder))
	}
	where := "WHERE " + strings.Join(whereParts, " AND ")
	var total int
	if err := d.QueryRow(`SELECT count(*) FROM web_fingerprint_expression_rules `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := d.Query(`
SELECT id, fingerprint_id, name, technology, category, parent_category, company,
       expression, source, source_url, license, package, package_version
FROM web_fingerprint_expression_rules `+where+`
ORDER BY name, id
LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []WebFingerprintExpressionRuleView{}
	for rows.Next() {
		var (
			rule WebFingerprintExpressionRuleView
			raw  []byte
		)
		if err := rows.Scan(&rule.ID, &rule.FingerprintID, &rule.Name, &rule.Technology,
			&rule.Category, &rule.ParentCategory, &rule.Company, &raw, &rule.Source,
			&rule.SourceURL, &rule.License, &rule.Package, &rule.PackageVersion); err != nil {
			return nil, 0, err
		}
		var expr fingerprintExpression
		if err := json.Unmarshal(raw, &expr); err == nil && compileExpression(&expr) {
			rule.Summary = expressionSummary(expr.Roots)
		}
		out = append(out, rule)
	}
	return out, total, rows.Err()
}

// ListWebFingerprintExpressionFacets summarizes broad categories and vendors.
// The list is capped so the read-only browser stays useful without turning the
// page into an unbounded taxonomy dump.
func (d *DB) ListWebFingerprintExpressionFacets(limit int) (WebFingerprintExpressionFacets, error) {
	if limit <= 0 {
		limit = 24
	}
	if limit > 100 {
		limit = 100
	}
	out := WebFingerprintExpressionFacets{
		Categories: []WebFingerprintExpressionFacet{},
		Companies:  []WebFingerprintExpressionFacet{},
	}
	categoryRows, err := d.Query(`
SELECT COALESCE(NULLIF(parent_category, ''), NULLIF(category, '')) AS value, count(*)
FROM web_fingerprint_expression_rules
WHERE enabled AND COALESCE(NULLIF(parent_category, ''), NULLIF(category, '')) IS NOT NULL
GROUP BY value
ORDER BY count(*) DESC, value
LIMIT $1`, limit)
	if err != nil {
		return out, err
	}
	defer categoryRows.Close()
	for categoryRows.Next() {
		var facet WebFingerprintExpressionFacet
		if err := categoryRows.Scan(&facet.Value, &facet.Count); err != nil {
			return out, err
		}
		out.Categories = append(out.Categories, facet)
	}
	if err := categoryRows.Err(); err != nil {
		return out, err
	}
	companyRows, err := d.Query(`
SELECT company, count(*)
FROM web_fingerprint_expression_rules
WHERE enabled AND company <> ''
GROUP BY company
ORDER BY count(*) DESC, company
LIMIT $1`, limit)
	if err != nil {
		return out, err
	}
	defer companyRows.Close()
	for companyRows.Next() {
		var facet WebFingerprintExpressionFacet
		if err := companyRows.Scan(&facet.Value, &facet.Count); err != nil {
			return out, err
		}
		out.Companies = append(out.Companies, facet)
	}
	return out, companyRows.Err()
}

func expressionSummary(roots []fingerprintExprNode) string {
	counts := map[string]int{}
	var walk func(node *fingerprintExprNode)
	walk = func(node *fingerprintExprNode) {
		if len(node.Conditions) > 0 {
			for i := range node.Conditions {
				walk(&node.Conditions[i])
			}
			return
		}
		key := node.Location + " " + node.MatchType
		counts[key]++
	}
	for i := range roots {
		walk(&roots[i])
	}
	order := []string{"header contains", "title contains", "body contains", "header not_contains", "title not_contains", "body not_contains"}
	parts := make([]string, 0, len(counts))
	for _, key := range order {
		if counts[key] > 0 {
			parts = append(parts, fmt.Sprintf("%s ×%d", key, counts[key]))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	if len(roots) > 1 {
		parts = append(parts, "OR alternatives")
	}
	return strings.Join(parts, " · ")
}

func compileExpression(expr *fingerprintExpression) bool {
	if expr == nil || len(expr.Roots) == 0 {
		return false
	}
	for i := range expr.Roots {
		if !compileExprNode(&expr.Roots[i]) {
			return false
		}
	}
	return true
}

func compileExprNode(node *fingerprintExprNode) bool {
	if len(node.Conditions) > 0 {
		logic := strings.ToUpper(strings.TrimSpace(node.Logic))
		if logic != "AND" && logic != "OR" {
			return false
		}
		node.Logic = logic
		for i := range node.Conditions {
			if !compileExprNode(&node.Conditions[i]) {
				return false
			}
		}
		return true
	}
	location := strings.ToLower(strings.TrimSpace(node.Location))
	matchType := strings.ToLower(strings.TrimSpace(node.MatchType))
	pattern := strings.TrimSpace(node.Pattern)
	if location != "header" && location != "body" && location != "title" {
		return false
	}
	if matchType != "contains" && matchType != "not_contains" {
		return false
	}
	if pattern == "" || len(pattern) > 512 {
		return false
	}
	node.Location = location
	node.MatchType = matchType
	node.Pattern = pattern
	node.patternLower = strings.ToLower(pattern)
	return true
}

// expressionAnchors returns a safe prefilter for a rule. Roots are OR
// alternatives, so every root must contribute at least one necessary positive
// pattern; otherwise a match could come from the anchorless branch. The
// returned list is deliberately evaluated with anyAnchorPresent (OR), which is
// weaker than the expression itself but never skips a real match.
func expressionAnchors(roots []fingerprintExprNode) []string {
	seen := map[string]bool{}
	out := []string{}
	for i := range roots {
		required := expressionRequiredPatterns(&roots[i])
		if len(required) == 0 {
			return nil
		}
		for _, pattern := range required {
			if pattern != "" && !seen[pattern] {
				seen[pattern] = true
				out = append(out, pattern)
			}
		}
	}
	return out
}

// expressionRequiredPatterns returns a set of positive patterns where at least
// one must be present whenever the node matches. A leaf "contains" returns its
// pattern. AND picks the child requirement set with the strongest shortest
// alternative because every child must match. OR unions every child's set and
// gives up when any branch can match without a positive pattern.
func expressionRequiredPatterns(node *fingerprintExprNode) []string {
	if len(node.Conditions) == 0 {
		if node.MatchType == "contains" {
			return []string{node.patternLower}
		}
		return nil
	}
	if node.Logic == "OR" {
		seen := map[string]bool{}
		out := []string{}
		for i := range node.Conditions {
			required := expressionRequiredPatterns(&node.Conditions[i])
			if len(required) == 0 {
				return nil
			}
			for _, pattern := range required {
				if pattern != "" && !seen[pattern] {
					seen[pattern] = true
					out = append(out, pattern)
				}
			}
		}
		return out
	}
	var best []string
	bestShortest := 0
	for i := range node.Conditions {
		required := expressionRequiredPatterns(&node.Conditions[i])
		if len(required) == 0 {
			continue
		}
		shortest := len(required[0])
		for _, pattern := range required[1:] {
			if len(pattern) < shortest {
				shortest = len(pattern)
			}
		}
		if shortest > bestShortest {
			best = required
			bestShortest = shortest
		}
	}
	return best
}

// matchWebFingerprintExpressionRules labels an asset from the bundled pack.
func matchWebFingerprintExpressionRules(rules []WebFingerprintExpressionRule, a *ingest.Asset) []string {
	if a == nil || len(rules) == 0 {
		return nil
	}
	haystack := fingerprintHaystacks(a)
	if len(haystack) == 0 {
		return nil
	}
	combined := haystack["header"] + "\n" + haystack["body"] + "\n" + haystack["title"]
	var out []string
	seen := map[string]bool{}
	for _, tech := range a.Technologies {
		seen[strings.ToLower(strings.TrimSpace(tech))] = true
	}
	for _, rule := range rules {
		if len(rule.Anchors) == 0 {
			continue
		}
		if !anyAnchorPresent(combined, rule.Anchors) {
			continue
		}
		if !expressionMatches(rule.Roots, haystack) {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(rule.Technology))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, rule.Technology)
	}
	return out
}

func fingerprintHaystacks(a *ingest.Asset) map[string]string {
	header := ""
	if len(a.ResponseHeaders) > 0 {
		keys := make([]string, 0, len(a.ResponseHeaders))
		for key := range a.ResponseHeaders {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var b strings.Builder
		for _, key := range keys {
			for _, value := range a.ResponseHeaders[key] {
				b.WriteString(key)
				b.WriteString(": ")
				b.WriteString(value)
				b.WriteByte('\n')
			}
		}
		header = strings.ToLower(b.String())
	}
	out := map[string]string{}
	if header != "" {
		out["header"] = header
	}
	if body := strings.ToLower(a.ResponseBodyPreview); body != "" {
		out["body"] = body
	}
	if title := strings.ToLower(a.PageTitle); title != "" {
		out["title"] = title
	}
	return out
}

func anyAnchorPresent(combined string, anchors []string) bool {
	for _, anchor := range anchors {
		if strings.Contains(combined, anchor) {
			return true
		}
	}
	return false
}

func expressionMatches(roots []fingerprintExprNode, haystack map[string]string) bool {
	for i := range roots {
		if exprNodeMatches(&roots[i], haystack) {
			return true
		}
	}
	return false
}

func exprNodeMatches(node *fingerprintExprNode, haystack map[string]string) bool {
	if len(node.Conditions) > 0 {
		if node.Logic == "OR" {
			for i := range node.Conditions {
				if exprNodeMatches(&node.Conditions[i], haystack) {
					return true
				}
			}
			return false
		}
		for i := range node.Conditions {
			if !exprNodeMatches(&node.Conditions[i], haystack) {
				return false
			}
		}
		return true
	}
	value := haystack[node.Location]
	if value == "" {
		return false
	}
	contains := strings.Contains(value, node.patternLower)
	if node.MatchType == "not_contains" {
		return !contains
	}
	return contains
}

// loadWebFingerprintExpressionRules caches the bundled pack for the process.
// Unlike operator-edited flat rules, this pack only changes with a release.
func (s *AssetStore) loadWebFingerprintExpressionRules() []WebFingerprintExpressionRule {
	if s.fpExprLoaded {
		return s.fpExprRules
	}
	s.fpExprLoaded = true
	if s.db == nil {
		return nil
	}
	s.db.fpExprOnce.Do(func() {
		s.db.fpExprCache, s.db.fpExprCacheErr = s.db.ListWebFingerprintExpressionRules()
	})
	if s.db.fpExprCacheErr != nil {
		return nil
	}
	s.fpExprRules = s.db.fpExprCache
	return s.fpExprRules
}
