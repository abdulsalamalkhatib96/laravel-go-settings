package settings

import "sort"

// GroupNames returns a sorted independent list of registered group names.
// No settings values or schema defaults are exposed. It is safe to call
// concurrently with Register.
func (m *Manager) GroupNames() []string {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	names := make([]string, 0, len(m.registry))
	for name := range m.registry {
		names = append(names, name)
	}
	m.mu.RUnlock()
	sort.Strings(names)
	return names
}
