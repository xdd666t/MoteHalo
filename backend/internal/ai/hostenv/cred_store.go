package hostenv

import (
	"sync"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/platform"
)

type OSCredentialStore struct{}

var _ spi.CredentialStore = OSCredentialStore{}

func (OSCredentialStore) Read(spec platform.CredentialSpec) ([]byte, bool, error) {
	return platform.ReadCredential(spec)
}

func (OSCredentialStore) ReadWithUser(spec platform.CredentialSpec) (string, []byte, bool, error) {
	return platform.ReadCredentialWithUser(spec)
}

func (OSCredentialStore) Write(spec platform.CredentialSpec, secret []byte) error {
	return platform.WriteCredential(spec, secret)
}

func (OSCredentialStore) Delete(spec platform.CredentialSpec) error {
	return platform.DeleteCredential(spec)
}

type memoryCredEntry struct {
	spec   platform.CredentialSpec
	secret []byte
}

type MemoryCredentialStore struct {
	mu      sync.RWMutex
	entries []memoryCredEntry
	failErr error
}

var _ spi.CredentialStore = (*MemoryCredentialStore)(nil)

func NewMemoryCredentialStore() *MemoryCredentialStore {
	return &MemoryCredentialStore{}
}

func (m *MemoryCredentialStore) SetFailErr(err error) {
	m.mu.Lock()
	m.failErr = err
	m.mu.Unlock()
}

func credSpecMatchesService(a, b platform.CredentialSpec) bool {
	if a.EffectiveKind() != b.EffectiveKind() {
		return false
	}
	if a.EffectiveService() != "" && a.EffectiveService() == b.EffectiveService() {
		return true
	}
	return a.EffectiveWindowsTarget() != "" && a.EffectiveWindowsTarget() == b.EffectiveWindowsTarget()
}

func credSpecMatchesExact(stored, query platform.CredentialSpec) bool {
	if !credSpecMatchesService(stored, query) {
		return false
	}
	qAcct := query.EffectiveAccount()
	if qAcct == "" {
		return true
	}
	return stored.EffectiveAccount() == qAcct
}

func (m *MemoryCredentialStore) Read(spec platform.CredentialSpec) ([]byte, bool, error) {
	_, raw, ok, err := m.ReadWithUser(spec)
	return raw, ok, err
}

func (m *MemoryCredentialStore) ReadWithUser(spec platform.CredentialSpec) (string, []byte, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.failErr != nil {
		return "", nil, false, m.failErr
	}
	for i := len(m.entries) - 1; i >= 0; i-- {
		ent := m.entries[i]
		if credSpecMatchesExact(ent.spec, spec) {
			return ent.spec.EffectiveAccount(), append([]byte(nil), ent.secret...), true, nil
		}
	}
	return "", nil, false, nil
}

func (m *MemoryCredentialStore) Write(spec platform.CredentialSpec, secret []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failErr != nil {
		return m.failErr
	}
	filtered := m.entries[:0]
	for _, ent := range m.entries {
		if spec.ClearServiceBeforeWrite {
			if credSpecMatchesService(ent.spec, spec) {
				continue
			}
		} else if credSpecMatchesService(ent.spec, spec) && ent.spec.EffectiveAccount() == spec.EffectiveAccount() {
			continue
		}
		filtered = append(filtered, ent)
	}
	m.entries = append(filtered, memoryCredEntry{
		spec:   spec,
		secret: append([]byte(nil), secret...),
	})
	return nil
}

func (m *MemoryCredentialStore) Delete(spec platform.CredentialSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failErr != nil {
		return m.failErr
	}
	filtered := m.entries[:0]
	for _, ent := range m.entries {
		if spec.EffectiveAccount() == "" || spec.ClearServiceBeforeWrite {
			if credSpecMatchesService(ent.spec, spec) {
				continue
			}
		} else if credSpecMatchesService(ent.spec, spec) && ent.spec.EffectiveAccount() == spec.EffectiveAccount() {
			continue
		}
		filtered = append(filtered, ent)
	}
	m.entries = filtered
	return nil
}
