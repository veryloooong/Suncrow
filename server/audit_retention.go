package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	userAuditRetentionEnv      = "SUNCROW_USER_AUDIT_RETENTION_DAYS"
	userAuditRetentionInterval = 24 * time.Hour
	maxUserAuditRetentionDays  = 36500
)

func parseAuditRetentionDays(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	days, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errors.New("must be a whole number of days")
	}
	if days < 0 {
		return 0, errors.New("must not be negative")
	}
	if days > maxUserAuditRetentionDays {
		return 0, fmt.Errorf("must not exceed %d days", maxUserAuditRetentionDays)
	}
	return days, nil
}

// runUserAuditRetention prunes old auth.* and user.* audit rows when
// SUNCROW_USER_AUDIT_RETENTION_DAYS is set to a positive number of days.
// It intentionally leaves all other audit_events families untouched.
func (s *Server) runUserAuditRetention(ctx context.Context) {
	days, err := parseAuditRetentionDays(os.Getenv(userAuditRetentionEnv))
	if err != nil {
		log.Printf("[audit] invalid %s: %v; user audit retention disabled", userAuditRetentionEnv, err)
		return
	}
	if days == 0 {
		return
	}
	ticker := time.NewTicker(userAuditRetentionInterval)
	defer ticker.Stop()
	prune := func() {
		if s.m == nil || s.m.pg == nil {
			return
		}
		cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
		removed, err := s.m.pg.PruneUserAudit(cutoff)
		if err != nil {
			log.Printf("[audit] prune user audit older than %s: %v", cutoff.UTC().Format(time.RFC3339), err)
			return
		}
		if removed > 0 {
			log.Printf("[audit] removed %d user/auth audit events older than %s", removed, cutoff.UTC().Format(time.RFC3339))
		}
	}
	prune()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			prune()
		}
	}
}
