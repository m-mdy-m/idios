package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestNoFallbackStaysOnSelectedProvider(t *testing.T) {
	var fallbackCalls atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fallbackCalls.Add(1)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer local.Close()

	manager, err := NewManager("")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	manager.mu.Lock()
	manager.state.Providers = []ProviderConfig{
		{ID: "cloud", Name: "Cloud", Type: ProviderOpenRouter, BaseURL: "https://cloud.invalid/api/v1", APIKey: "test-key", Enabled: true, DefaultModel: "a"},
		{ID: "local", Name: "Local", Type: ProviderOllama, BaseURL: local.URL, Enabled: true, DefaultModel: "b"},
	}
	manager.state.Config.Mode = ModeCloudFirst
	manager.state.Config.AllowLocalFallback = true
	manager.rebuildProvidersLocked()
	manager.mu.Unlock()

	request := GenerateRequest{ProviderID: "cloud", Model: "a", TimeoutSeconds: 5, Messages: []Message{{Role: "user", Content: "hi"}}}
	request.NoFallback = true
	if _, err := manager.Generate(context.Background(), request); err == nil {
		t.Fatal("pinned request succeeded")
	}
	if got := fallbackCalls.Load(); got != 0 {
		t.Fatalf("pinned request reached the fallback provider %d times", got)
	}
	// Control: the same request without pinning does fall back.
	request.NoFallback = false
	_, _ = manager.Generate(context.Background(), request)
	if fallbackCalls.Load() == 0 {
		t.Fatal("test setup does not exercise fallback")
	}
}

func TestOllamaIsLocalOnlyOnLoopback(t *testing.T) {
	tests := []struct {
		name    string
		baseURL string
		trusted bool
		want    bool
	}{
		{name: "IPv4 loopback", baseURL: "http://127.0.0.1:11434", want: true},
		{name: "localhost", baseURL: "http://localhost:11434", want: true},
		{name: "IPv6 loopback", baseURL: "http://[::1]:11434", want: true},
		{name: "private LAN address", baseURL: "http://192.168.1.20:11434", trusted: true, want: false},
		{name: "public hostname", baseURL: "https://ollama.example.com", want: false},
		{name: "trusted-local flag does not make remote Ollama local", baseURL: "http://10.0.0.2:11434", trusted: true, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := ProviderConfig{ID: "ollama-test", Name: "Ollama test", Type: ProviderOllama, BaseURL: test.baseURL, TrustedLocal: test.trusted}
			if got := isConfigLocal(cfg); got != test.want {
				t.Fatalf("isConfigLocal(%q) = %t, want %t", test.baseURL, got, test.want)
			}
			provider, err := newProvider(cfg)
			if test.name == "public hostname" {
				if err == nil {
					t.Fatal("a public Ollama endpoint must be rejected")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := provider.Local(); got != test.want {
				t.Fatalf("provider.Local() for %q = %t, want %t", test.baseURL, got, test.want)
			}
		})
	}
}
