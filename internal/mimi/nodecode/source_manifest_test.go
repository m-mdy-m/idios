package nodecode

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type vendoredSourceManifest struct {
	Engine struct {
		Repository string         `json:"repository"`
		Commit     string         `json:"commit"`
		Files      []vendoredFile `json:"files"`
	} `json:"engine"`
	Cells struct {
		Repository string         `json:"repository"`
		Commit     string         `json:"commit"`
		Files      []vendoredFile `json:"files"`
	} `json:"cells"`
}

type vendoredFile struct {
	Path string `json:"path"`
	SHA  string `json:"sha"`
}

func gitBlobSHA(data []byte) string {
	header := []byte(fmt.Sprintf("blob %d\x00", len(data)))
	hash := sha1.New()
	_, _ = hash.Write(header)
	_, _ = hash.Write(data)
	return hex.EncodeToString(hash.Sum(nil))
}

func TestVendoredNodecodeSourcesMatchPinnedUpstream(t *testing.T) {
	const root = "vendor/nodecode"
	raw, err := os.ReadFile(filepath.Join(root, "source-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest vendoredSourceManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode vendored source manifest: %v", err)
	}

	release := PinnedRelease()
	if len(manifest.Engine.Files) != 166 {
		t.Fatalf("vendored Nodecode file count = %d, want 166", len(manifest.Engine.Files))
	}
	if len(manifest.Cells.Files) != 4 {
		t.Fatalf("vendored context Cell file count = %d, want 4", len(manifest.Cells.Files))
	}
	if manifest.Engine.Repository != "nodecode-ai/nodecode" {
		t.Fatalf("Nodecode source repository = %q", manifest.Engine.Repository)
	}
	if manifest.Engine.Commit != release.Commit {
		t.Fatalf("vendored Nodecode commit = %s, pinned runtime commit = %s", manifest.Engine.Commit, release.Commit)
	}
	if manifest.Cells.Repository != "nodecode-ai/cells" {
		t.Fatalf("Cells source repository = %q", manifest.Cells.Repository)
	}
	if manifest.Cells.Commit == "" {
		t.Fatal("vendored Cells commit is empty")
	}

	upstream, err := os.ReadFile(filepath.Join(root, "UPSTREAM.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(upstream), manifest.Engine.Commit) ||
		!strings.Contains(string(upstream), manifest.Cells.Commit) {
		t.Fatal("UPSTREAM.md does not document both manifest pins")
	}
	buildScript, err := os.ReadFile(filepath.Join("..", "..", "..", "tools", "mimi", "build-nodecode.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(buildScript), manifest.Engine.Commit) ||
		!strings.Contains(string(buildScript), manifest.Cells.Commit) ||
		!strings.Contains(string(buildScript), `"cells":{"context":"tools/nodecode-context"}`) {
		t.Fatal("Nodecode source build script does not use both manifest pins")
	}

	system, err := os.ReadFile(filepath.Join(root, "nodecode.asd"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(system), `:version "0.1.23"`) {
		t.Fatalf("vendored ASDF version does not match %s", release.Version)
	}

	check := func(label, base string, files []vendoredFile) {
		t.Helper()
		for _, file := range files {
			path := filepath.Join(base, filepath.FromSlash(file.Path))
			data, err := os.ReadFile(path)
			if err != nil {
				t.Errorf("%s source %s: %v", label, file.Path, err)
				continue
			}
			if got := gitBlobSHA(data); got != file.SHA {
				t.Errorf("%s source %s has Git blob SHA %s, want %s", label, file.Path, got, file.SHA)
			}
		}
	}
	check("Nodecode", root, manifest.Engine.Files)
	check("Cells", filepath.Join(root, "cells"), manifest.Cells.Files)
}
