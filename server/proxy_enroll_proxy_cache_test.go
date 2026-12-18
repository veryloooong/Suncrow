package server

import (
	"sync"
	"testing"
	"time"
)

func TestEnrollProxyCachePutGetDelete(t *testing.T) {
	var cache enrollProxyCache
	expiresAt := time.Now().Add(time.Minute)
	cache.put("hash-1", "socks5://proxy.example:1080", expiresAt)
	if got := cache.get("hash-1"); got != "socks5://proxy.example:1080" {
		t.Fatalf("get = %q", got)
	}
	cache.put("hash-1", "http://proxy.example:8080", expiresAt)
	if got := cache.get("hash-1"); got != "http://proxy.example:8080" {
		t.Fatalf("updated get = %q", got)
	}
	cache.delete("hash-1")
	if got := cache.get("hash-1"); got != "" {
		t.Fatalf("get after delete = %q", got)
	}
	if got := cache.get(""); got != "" {
		t.Fatalf("empty key get = %q", got)
	}
	cache.put("", "socks5://proxy.example:1080", expiresAt)
	cache.put("hash-2", "", expiresAt)
	if got := cache.get("hash-2"); got != "" {
		t.Fatalf("empty value get = %q", got)
	}
}

func TestEnrollProxyCacheExpires(t *testing.T) {
	var cache enrollProxyCache
	cache.put("expired", "socks5://proxy.example:1080", time.Now().Add(-time.Second))
	if got := cache.get("expired"); got != "" {
		t.Fatalf("expired get = %q", got)
	}
	cache.put("old", "socks5://old.example:1080", time.Now().Add(-time.Second))
	cache.put("new", "socks5://new.example:1080", time.Now().Add(time.Minute))
	cache.mu.Lock()
	_, hasOld := cache.entries["old"]
	cache.mu.Unlock()
	if hasOld {
		t.Fatal("put did not evict expired entries")
	}
	if got := cache.get("new"); got != "socks5://new.example:1080" {
		t.Fatalf("new get = %q", got)
	}
}

func TestEnrollProxyCacheConcurrentAccess(t *testing.T) {
	var cache enrollProxyCache
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				cache.put("hash", "socks5://proxy.example:1080", time.Now().Add(time.Minute))
				_ = cache.get("hash")
				cache.delete("hash")
			}
		}()
	}
	wg.Wait()
}
