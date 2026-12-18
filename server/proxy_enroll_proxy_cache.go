package server

import (
	"sync"
	"time"
)

type enrollProxyEntry struct {
	proxyURL  string
	expiresAt time.Time
}

// enrollProxyCache keeps an operator-supplied outbound proxy in panel memory
// only for the lifetime of the pending enrollment token. The one-click
// installer is rendered server-side from the token alone, so it needs the
// proxy until the agent enrolls or the token expires. Nothing is written to
// the database, logs or node DTOs.
type enrollProxyCache struct {
	mu      sync.Mutex
	entries map[string]enrollProxyEntry
}

func (c *enrollProxyCache) put(tokenHash, proxyURL string, expiresAt time.Time) {
	if tokenHash == "" || proxyURL == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]enrollProxyEntry)
	}
	now := time.Now()
	for key, entry := range c.entries {
		if !entry.expiresAt.After(now) {
			delete(c.entries, key)
		}
	}
	c.entries[tokenHash] = enrollProxyEntry{proxyURL: proxyURL, expiresAt: expiresAt}
}

func (c *enrollProxyCache) get(tokenHash string) string {
	if tokenHash == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[tokenHash]
	if !ok {
		return ""
	}
	if !entry.expiresAt.After(time.Now()) {
		delete(c.entries, tokenHash)
		return ""
	}
	return entry.proxyURL
}

func (c *enrollProxyCache) delete(tokenHash string) {
	if tokenHash == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, tokenHash)
}
