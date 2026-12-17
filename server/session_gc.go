package server

import (
	"context"
	"log"
	"time"
)

const sessionGCInterval = time.Hour

// runSessionGC removes expired user_sessions rows once at startup and then
// hourly. Revoked sessions that have not expired yet are kept for audit.
func (s *Server) runSessionGC(ctx context.Context) {
	ticker := time.NewTicker(sessionGCInterval)
	defer ticker.Stop()
	for {
		if s.m != nil && s.m.pg != nil {
			removed, err := s.m.pg.DeleteExpiredSessions()
			if err != nil {
				log.Printf("[auth] expired session cleanup: %v", err)
			} else if removed > 0 {
				log.Printf("[auth] removed %d expired session(s)", removed)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
