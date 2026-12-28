package modelproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxyForwardsOnlyTheApprovedRequest(t *testing.T) {
	var path, auth, cookie, sent string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		path, auth, cookie, sent = r.URL.RequestURI(), r.Header.Get("Authorization"), r.Header.Get("Cookie"), string(body)
		io.WriteString(w, "answer")
	}))
	defer model.Close()
	proxy, err := Start(Upstream{URL: model.URL + "/v1/chat", APIKey: "real", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()

	call := func(method, token, body string) (int, string) {
		request, _ := http.NewRequest(method, proxy.Endpoint()+"/admin?x=1", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Cookie", "secret=1")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		answer, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(answer)
	}

	for name, refused := range map[string]struct {
		method, token, body string
		status              int
	}{
		"wrong token":   {"POST", "real", `{"model":"m"}`, 401},
		"no token":      {"POST", "", `{"model":"m"}`, 401},
		"get":           {"GET", proxy.Token(), "", 405},
		"other model":   {"POST", proxy.Token(), `{"model":"other"}`, 403},
		"other casing":  {"POST", proxy.Token(), `{"Model":"m"}`, 403},
		"last key wins": {"POST", proxy.Token(), `{"model":"m","model":"other"}`, 403},
		"not json":      {"POST", proxy.Token(), `nope`, 403},
	} {
		if status, _ := call(refused.method, refused.token, refused.body); status != refused.status {
			t.Errorf("%s: status %d, want %d", name, status, refused.status)
		}
	}
	if path != "" {
		t.Fatalf("a refused request reached the provider: %s", path)
	}

	status, answer := call("POST", proxy.Token(), `{"model":"other","model":"m"}`)
	if status != 200 || answer != "answer" {
		t.Fatalf("status %d answer %q", status, answer)
	}
	if path != "/v1/chat" || auth != "Bearer real" || cookie != "" || sent != `{"model":"m"}` {
		t.Fatalf("forwarded path=%q auth=%q cookie=%q body=%s", path, auth, cookie, sent)
	}
}

func TestProxyDoesNotFollowRedirects(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the redirect was followed")
	}))
	defer elsewhere.Close()
	model := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusTemporaryRedirect))
	defer model.Close()
	proxy, err := Start(Upstream{URL: model.URL, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	request, _ := http.NewRequest("POST", proxy.Endpoint(), strings.NewReader(`{"model":"m"}`))
	request.Header.Set("X-Api-Key", proxy.Token())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d", response.StatusCode)
	}
}
