package main

import (
	"bytes"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMimiWorkspacePageURLPreservesBasePathAndExistingQuery(t *testing.T) {
	refreshAt := time.Unix(0, 123456789)
	target, err := mimiWorkspacePageURL("http://127.0.0.1:43170/desktop?lang=en#old", refreshAt)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "http" || parsed.Host != "127.0.0.1:43170" || parsed.Path != "/desktop/mimi" {
		t.Fatalf("unexpected Mimi workspace URL: %s", target)
	}
	query := parsed.Query()
	if query.Get("lang") != "en" || query.Get("workspace_refresh") != "123456789" {
		t.Fatalf("unexpected Mimi workspace URL query: %v", query)
	}
	if parsed.Fragment != "" || strings.Contains(target, "D:") {
		t.Fatalf("workspace URL must not carry a folder path or fragment: %s", target)
	}
}

func TestMimiWorkspacePageURLRequiresHTTPService(t *testing.T) {
	for _, value := range []string{"", "https://127.0.0.1:43170", "file:///tmp/idios"} {
		if _, err := mimiWorkspacePageURL(value, time.Now()); err == nil {
			t.Fatalf("mimiWorkspacePageURL(%q) unexpectedly succeeded", value)
		}
	}
}

func TestLocalWorkspaceURLUsesSafeDefaults(t *testing.T) {
	got, err := localWorkspaceURL("", 0)
	if err != nil {
		t.Fatalf("localWorkspaceURL returned error: %v", err)
	}
	if got != "http://127.0.0.1:43170" {
		t.Fatalf("URL = %q, want default loopback URL", got)
	}
}

func TestLocalWorkspaceURLAcceptsLoopbackOnly(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "localhost", "::1"} {
		t.Run(host, func(t *testing.T) {
			got, err := localWorkspaceURL(host, 43210)
			if err != nil {
				t.Fatalf("localWorkspaceURL(%q) returned error: %v", host, err)
			}
			if got == "" {
				t.Fatal("URL is empty")
			}
		})
	}
}

func TestLocalWorkspaceURLRejectsNonLoopbackHosts(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "192.0.2.10", "idios.example"} {
		t.Run(host, func(t *testing.T) {
			if _, err := localWorkspaceURL(host, 43170); err == nil {
				t.Fatalf("localWorkspaceURL(%q) accepted a non-loopback host", host)
			}
		})
	}
}

func TestLocalWorkspaceURLRejectsInvalidPortByUsingDefault(t *testing.T) {
	got, err := localWorkspaceURL("127.0.0.1", 70000)
	if err != nil {
		t.Fatalf("localWorkspaceURL returned error: %v", err)
	}
	if got != "http://127.0.0.1:43170" {
		t.Fatalf("URL = %q, want default port", got)
	}
}

func TestProbeServiceRequiresHealthyJSONResponse(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		want       bool
	}{
		{name: "healthy", statusCode: http.StatusOK, body: `{"status":"ok"}`, want: true},
		{name: "not healthy", statusCode: http.StatusOK, body: `{"status":"starting"}`, want: false},
		{name: "wrong status code", statusCode: http.StatusServiceUnavailable, body: `{"status":"ok"}`, want: false},
		{name: "invalid json", statusCode: http.StatusOK, body: "not-json", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.statusCode)
				_, _ = fmt.Fprint(w, test.body)
			}))
			defer server.Close()
			if got := probeService(server.URL); got != test.want {
				t.Fatalf("probeService() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestDesktopIconUsesEmbeddedIDIOSBrandMark(t *testing.T) {
	signature := []byte{137, 80, 78, 71, 13, 10, 26, 10}
	if len(idiosDesktopIcon) < len(signature) || !bytes.Equal(idiosDesktopIcon[:len(signature)], signature) {
		t.Fatal("embedded desktop icon is not a valid PNG brand mark")
	}
	if len(idiosTrayTemplateIcon) < len(signature) || !bytes.Equal(idiosTrayTemplateIcon[:len(signature)], signature) {
		t.Fatal("derived macOS tray template is not a valid PNG")
	}
	template, err := png.Decode(bytes.NewReader(idiosTrayTemplateIcon))
	if err != nil {
		t.Fatalf("decode tray template: %v", err)
	}
	bounds := template.Bounds()
	if _, _, _, alpha := template.At(bounds.Min.X, bounds.Min.Y).RGBA(); alpha != 0 {
		t.Fatal("tray template must preserve the transparent background")
	}
	visible := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := template.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			visible++
			if r != 0 || g != 0 || b != 0 {
				t.Fatal("tray template must be monochrome black with an alpha mask")
			}
		}
	}
	if visible < 100 {
		t.Fatalf("tray template contains only %d visible pixels", visible)
	}
}
