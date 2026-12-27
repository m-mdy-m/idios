package nodecode

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestPinnedReleaseInventory(t *testing.T) {
	release := PinnedRelease()
	if release.Version != "v0.1.23" {
		t.Fatalf("pinned version = %q, want v0.1.23", release.Version)
	}
	if release.Commit != "4512b74b29585f9d1260edfc60c444ddaa99037e" {
		t.Fatalf("pinned commit = %q", release.Commit)
	}
	if release.License != "MIT" || release.Source != "https://github.com/nodecode-ai/nodecode" {
		t.Fatalf("unexpected license/source: %+v", release)
	}
	if strings.Join(release.AttributionFiles, ",") != "LICENSE,NOTICE" {
		t.Fatalf("attribution files = %v", release.AttributionFiles)
	}
	if len(release.Assets) != 4 {
		t.Fatalf("asset count = %d, want 4", len(release.Assets))
	}
	seen := map[string]bool{}
	for _, asset := range release.Assets {
		if asset.Platform == "" || seen[asset.Platform] {
			t.Fatalf("invalid or duplicate platform %q", asset.Platform)
		}
		seen[asset.Platform] = true
		if asset.Size <= 0 || asset.Archive == "" || asset.Name == "" {
			t.Fatalf("incomplete asset: %+v", asset)
		}
		if asset.SidecarName != asset.Name+".sha256" {
			t.Fatalf("sidecar name = %q for %q", asset.SidecarName, asset.Name)
		}
		if !sameDigest(asset.SHA256, asset.SHA256) || !sameDigest(asset.SidecarSHA256, asset.SidecarSHA256) {
			t.Fatalf("asset digest is malformed: %+v", asset)
		}
		if strings.EqualFold(asset.SHA256, asset.SidecarSHA256) {
			t.Fatalf("archive and sidecar digests unexpectedly match: %+v", asset)
		}
	}

	mutated := PinnedRelease()
	mutated.Assets[0].Name = "changed"
	mutated.AttributionFiles[0] = "changed"
	fresh := PinnedRelease()
	if fresh.Assets[0].Name == "changed" || fresh.AttributionFiles[0] == "changed" {
		t.Fatal("PinnedRelease returned shared mutable state")
	}
}

func TestReleaseAssetFor(t *testing.T) {
	release := PinnedRelease()
	windows, ok := release.AssetFor("windows", "amd64")
	if !ok {
		t.Fatal("windows/amd64 asset not found")
	}
	if windows.SHA256 != "725e86bbd2e29c8d2f3ff62bac2d1596905d40d0dc1cb24f4e29118607651a3e" {
		t.Fatalf("unexpected windows digest: %s", windows.SHA256)
	}
	for _, platform := range [][2]string{{"windows", "arm64"}, {"linux", "arm64"}, {"plan9", "amd64"}} {
		if _, ok := release.AssetFor(platform[0], platform[1]); ok {
			t.Fatalf("unsupported platform %s/%s returned an asset", platform[0], platform[1])
		}
	}
}

func TestVerifyArchive(t *testing.T) {
	content := []byte("pinned nodecode archive bytes")
	path := filepath.Join(t.TempDir(), "nodecode.zip")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	asset := ReleaseAsset{
		Platform: "windows/amd64",
		Archive:  "zip",
		Name:     "nodecode.zip",
		Size:     int64(len(content)),
		SHA256:   testDigest(content),
	}
	if err := VerifyArchive(path, asset); err != nil {
		t.Fatalf("VerifyArchive valid: %v", err)
	}

	wrongDigest := asset
	wrongDigest.SHA256 = testDigest([]byte("other"))
	if err := VerifyArchive(path, wrongDigest); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("wrong digest error = %v", err)
	}

	wrongSize := asset
	wrongSize.Size++
	if err := VerifyArchive(path, wrongSize); err == nil || !strings.Contains(err.Error(), "size") {
		t.Fatalf("wrong size error = %v", err)
	}

	missingSize := asset
	missingSize.Size = 0
	if err := VerifyArchive(path, missingSize); err == nil {
		t.Fatal("missing pinned size was accepted")
	}

	if err := VerifyArchive(filepath.Join(t.TempDir(), "missing"), asset); err == nil {
		t.Fatal("missing archive was accepted")
	}

	dir := t.TempDir()
	if err := VerifyArchive(dir, asset); err == nil {
		t.Fatal("directory was accepted as an archive")
	}
}

func TestVerifySidecar(t *testing.T) {
	archiveDigest := testDigest([]byte("archive"))
	asset := ReleaseAsset{
		Name:   "nodecode.zip",
		Size:   7,
		SHA256: archiveDigest,
	}
	sidecar := []byte(archiveDigest + "  nodecode.zip\n")
	asset.SidecarSHA256 = testDigest(sidecar)
	dir := t.TempDir()
	path := filepath.Join(dir, asset.Name+".sha256")
	if err := os.WriteFile(path, sidecar, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifySidecar(path, asset); err != nil {
		t.Fatalf("VerifySidecar valid: %v", err)
	}

	tampered := append([]byte(nil), sidecar...)
	tampered[len(tampered)-1] = 'X'
	tamperedPath := filepath.Join(dir, "tampered.sha256")
	if err := os.WriteFile(tamperedPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifySidecar(tamperedPath, asset); err == nil || !strings.Contains(err.Error(), "sidecar sha256") {
		t.Fatalf("tampered sidecar error = %v", err)
	}

	wrongDigest := []byte(testDigest([]byte("wrong")) + "  nodecode.zip\n")
	wrongDigestAsset := asset
	wrongDigestAsset.SidecarSHA256 = testDigest(wrongDigest)
	wrongDigestPath := filepath.Join(dir, "wrong-digest.sha256")
	if err := os.WriteFile(wrongDigestPath, wrongDigest, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifySidecar(wrongDigestPath, wrongDigestAsset); err == nil || !strings.Contains(err.Error(), "sidecar digest") {
		t.Fatalf("wrong sidecar digest error = %v", err)
	}

	wrongName := []byte(archiveDigest + "  other.zip\n")
	wrongNameAsset := asset
	wrongNameAsset.SidecarSHA256 = testDigest(wrongName)
	wrongNamePath := filepath.Join(dir, "wrong-name.sha256")
	if err := os.WriteFile(wrongNamePath, wrongName, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifySidecar(wrongNamePath, wrongNameAsset); err == nil || !strings.Contains(err.Error(), "names") {
		t.Fatalf("wrong sidecar filename error = %v", err)
	}

	extraLine := []byte(archiveDigest + "  nodecode.zip\n" + archiveDigest + "  nodecode.zip\n")
	extraLineAsset := asset
	extraLineAsset.SidecarSHA256 = testDigest(extraLine)
	extraLinePath := filepath.Join(dir, "extra-line.sha256")
	if err := os.WriteFile(extraLinePath, extraLine, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifySidecar(extraLinePath, extraLineAsset); err == nil || !strings.Contains(err.Error(), "one checksum line") {
		t.Fatalf("multi-line sidecar error = %v", err)
	}

	large := []byte(strings.Repeat("a", maxSidecarBytes+1))
	largeAsset := asset
	largeAsset.SidecarSHA256 = testDigest(large)
	largePath := filepath.Join(dir, "large.sha256")
	if err := os.WriteFile(largePath, large, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifySidecar(largePath, largeAsset); err == nil || !strings.Contains(err.Error(), "unexpected size") {
		t.Fatalf("oversized sidecar error = %v", err)
	}

	if err := VerifySidecar(filepath.Join(dir, "missing.sha256"), asset); err == nil {
		t.Fatal("missing sidecar was accepted")
	}
}
