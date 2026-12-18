package ingest

import (
	"encoding/json"
	"fmt"
	"strings"
)

// trufflehogResult mirrors the fields the scan-node helper keeps after it has
// removed plaintext values. Raw/RawV2 never reach this parser.
type trufflehogResult struct {
	DetectorName   string `json:"DetectorName"`
	DecoderName    string `json:"DecoderName"`
	Verified       bool   `json:"Verified"`
	SecretHash     string `json:"suncrow_secret_sha256"`
	SecretPreview  string `json:"suncrow_secret_preview"`
	SourceURL      string `json:"suncrow_source_url"`
	SourceMetadata struct {
		Data struct {
			Filesystem struct {
				File string `json:"file"`
				Line int    `json:"line"`
			} `json:"Filesystem"`
		} `json:"Data"`
	} `json:"SourceMetadata"`
}

func (s *Result) addTrufflehog(line []byte) {
	var r trufflehogResult
	if s.full() {
		return
	}
	if json.Unmarshal(line, &r) != nil {
		s.Skipped++
		return
	}
	source := strings.TrimSpace(r.SourceURL)
	if source == "" {
		source = strings.TrimSpace(r.SourceMetadata.Data.Filesystem.File)
	}
	u, host := URL(source)
	if host == "" {
		s.Skipped++
		return
	}
	detector := strings.TrimSpace(r.DetectorName)
	if detector == "" {
		detector = "unknown"
	}
	tid := trufflehogTemplateID(detector)
	if tid == "" {
		s.Skipped++
		return
	}
	preview := strings.TrimSpace(r.SecretPreview)
	severity := "medium"
	if r.Verified {
		severity = "high"
	}
	title := detector + " secret"
	if r.Verified {
		title += " (verified)"
	}
	data, _ := json.Marshal(map[string]any{
		"detector":       detector,
		"decoder":        strings.TrimSpace(r.DecoderName),
		"verified":       r.Verified,
		"file":           u,
		"line":           r.SourceMetadata.Data.Filesystem.Line,
		"secret_preview": preview,
		"secret_hash":    strings.TrimSpace(r.SecretHash),
		"redacted":       true,
		"source":         "trufflehog",
	})
	s.Events++
	s.hosts[host] = true
	s.urls[u] = true
	s.Candidates = append(s.Candidates, Candidate{
		AssetKey: host, TemplateID: tid, Severity: severity, Title: title, Data: data,
	})
	s.Assets = append(s.Assets, Asset{Type: "service", URL: u})
	s.note("results", tid+" ("+severity+") on "+host)
	s.fact(fmt.Sprintf("trufflehog: %s matched in %s; unverified scanner result", detector, u),
		map[string]any{"detector": detector, "file": u, "line": r.SourceMetadata.Data.Filesystem.Line,
			"verified": r.Verified, "secret_preview": preview, "secret_hash": strings.TrimSpace(r.SecretHash)})
}

// trufflehogTemplateID turns a detector label into the same token shape nuclei
// template ids use, so candidate rows render consistently.
func trufflehogTemplateID(detector string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(detector)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '.', r == '>', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
		if b.Len() >= 80 {
			break
		}
	}
	id := strings.Trim(b.String(), "-")
	if id == "" {
		return ""
	}
	return token("trufflehog-" + id)
}
