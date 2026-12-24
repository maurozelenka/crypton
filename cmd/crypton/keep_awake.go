package main

import (
	"sync"
)

// keepAwakeManager holds a reference-counted OS sleep inhibitor (inspired by T3 Code's
// KeepAwake service) so active multi-step agent runs and large GGUF model downloads
// are not aborted by Windows sleep while letting the display turn off normally.
type keepAwakeManager struct {
	mu     sync.Mutex
	refs   int
	active bool
	apply  func(active bool) bool
}

func newKeepAwakeManager(apply func(active bool) bool) *keepAwakeManager {
	return &keepAwakeManager{apply: apply}
}

var defaultKeepAwake = newKeepAwakeManager(platformSetKeepAwake)

func (m *keepAwakeManager) acquire() func() {
	if m == nil {
		return func() {}
	}
	m.mu.Lock()
	m.refs++
	if m.refs == 1 && m.apply != nil {
		m.active = m.apply(true)
	}
	m.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			if m.refs > 0 {
				m.refs--
			}
			if m.refs == 0 && m.active {
				if m.apply != nil {
					_ = m.apply(false)
				}
				m.active = false
			}
			m.mu.Unlock()
		})
	}
}

func (m *keepAwakeManager) isActive() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active
}

func (m *keepAwakeManager) reset() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.refs = 0
	if m.active && m.apply != nil {
		_ = m.apply(false)
	}
	m.active = false
	m.mu.Unlock()
}
