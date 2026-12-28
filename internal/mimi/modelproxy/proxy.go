// Package modelproxy is the only path from an isolated agent runtime to a model.
// The runtime holds a random token that is worth nothing outside this process;
// the provider key, the URL and the model are fixed here by the host.
package modelproxy

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxRequestBytes bounds one model request, images included.
const maxRequestBytes = 32 << 20

// Upstream is the single destination a proxy forwards to.
type Upstream struct {
	URL    string // full request URL, path included
	APIKey string // empty for a local model that takes none
	Model  string // the only model the runtime may ask for
	// Anthropic sends the key as x-api-key instead of a bearer token.
	Anthropic bool
}

// Proxy serves one runtime on a loopback port until Close.
type Proxy struct {
	upstream Upstream
	token    string
	endpoint string
	client   *http.Client
	server   *http.Server
}

// Start listens on an ephemeral loopback port.
func Start(upstream Upstream) (*Proxy, error) {
	target, err := url.Parse(upstream.URL)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" || upstream.Model == "" {
		return nil, errors.New("model proxy needs an http(s) upstream URL and a model")
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &Proxy{
		upstream: upstream,
		token:    hex.EncodeToString(secret),
		endpoint: "http://" + listener.Addr().String(),
		// A redirect would carry the request, and maybe the key, somewhere the
		// host never approved.
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	p.server = &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = p.server.Serve(listener) }()
	return p, nil
}

// Endpoint is the base URL the runtime is given.
func (p *Proxy) Endpoint() string { return p.endpoint }

// Token is the credential the runtime is given instead of the provider key.
func (p *Proxy) Token() string { return p.token }

// Close stops the listener and cuts any streaming answer.
func (p *Proxy) Close() error { return p.server.Close() }

// ServeHTTP forwards a POST to the fixed upstream. The runtime's own path and
// query are ignored, so it cannot reach another route on the provider.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	given := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if given == "" {
		given = r.Header.Get("X-Api-Key")
	}
	if subtle.ConstantTimeCompare([]byte(given), []byte(p.token)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		http.Error(w, "request too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}
	// Decode into a map so that only the exact key "model" counts, then send
	// what was checked: a duplicate key cannot mean one thing here and another
	// at the provider.
	var fields map[string]json.RawMessage
	var model string
	if json.Unmarshal(body, &fields) != nil || json.Unmarshal(fields["model"], &model) != nil || model != p.upstream.Model {
		http.Error(w, "model not allowed", http.StatusForbidden)
		return
	}
	if body, err = json.Marshal(fields); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	out, err := http.NewRequestWithContext(r.Context(), http.MethodPost, p.upstream.URL, bytes.NewReader(body))
	if err != nil {
		http.Error(w, "bad upstream", http.StatusBadGateway)
		return
	}
	for _, name := range []string{"Content-Type", "Accept", "Anthropic-Version", "Anthropic-Beta"} {
		if value := r.Header.Get(name); value != "" {
			out.Header.Set(name, value)
		}
	}
	switch {
	case p.upstream.APIKey == "":
	case p.upstream.Anthropic:
		out.Header.Set("X-Api-Key", p.upstream.APIKey)
	default:
		out.Header.Set("Authorization", "Bearer "+p.upstream.APIKey)
	}
	response, err := p.client.Do(out)
	if err != nil {
		// The error names the upstream URL; the runtime does not need it.
		http.Error(w, "model provider unreachable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		http.Error(w, "model provider redirected", http.StatusBadGateway)
		return
	}
	for _, name := range []string{"Content-Type", "Retry-After"} {
		if value := response.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	flusher, _ := w.(http.Flusher)
	chunk := make([]byte, 16<<10)
	for {
		n, err := response.Body.Read(chunk)
		if n > 0 {
			if _, writeErr := w.Write(chunk[:n]); writeErr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}
