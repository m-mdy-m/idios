package ai

// ResolveRoute reports the provider and model a request would use first, and whether
// that provider runs locally, so callers can check privacy before sending content.
func (m *Manager) ResolveRoute(req GenerateRequest) (providerID, model string, local bool, err error) {
	configs, runtime := m.routingSnapshot()
	cfg, model, err := selectProvider(configs, runtime, req)
	if err != nil {
		return "", "", false, err
	}
	return cfg.ID, model, isConfigLocal(cfg), nil
}
