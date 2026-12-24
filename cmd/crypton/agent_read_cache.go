package main

import (
	"sync"
)

type cachedSource struct {
	modNano int64
	size    int64
	content string
	access  uint64
}

// sourceReadCache caches validated UTF-8 text reads keyed by (absPath, modTimeNano, size).
// Any modification on disk immediately invalidates the entry on the next Lstat check.
type sourceReadCache struct {
	mu      sync.Mutex
	entries map[string]cachedSource
	clock   uint64
	maxSize int
}

var defaultSourceCache = &sourceReadCache{
	entries: make(map[string]cachedSource),
	maxSize: 64,
}

func (c *sourceReadCache) get(absPath string, modNano, size int64) (string, bool) {
	if c == nil {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[absPath]
	if !ok || e.modNano != modNano || e.size != size {
		return "", false
	}
	c.clock++
	e.access = c.clock
	c.entries[absPath] = e
	return e.content, true
}

func (c *sourceReadCache) put(absPath string, modNano, size int64, content string) {
	if c == nil || len(content) > 512*1024 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clock++
	if len(c.entries) >= c.maxSize {
		var oldestKey string
		var oldestClock uint64 = ^uint64(0)
		for k, v := range c.entries {
			if v.access < oldestClock {
				oldestClock = v.access
				oldestKey = k
			}
		}
		if oldestKey != "" {
			delete(c.entries, oldestKey)
		}
	}
	c.entries[absPath] = cachedSource{
		modNano: modNano,
		size:    size,
		content: content,
		access:  c.clock,
	}
}

func (c *sourceReadCache) len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
