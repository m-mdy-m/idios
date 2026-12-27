package nodecode

import (
	"bufio"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
)

const (
	pinnedReleaseVersion = "v0.1.23"
	pinnedReleaseCommit  = "4512b74b29585f9d1260edfc60c444ddaa99037e"
	pinnedReleaseLicense = "MIT"
	pinnedReleaseSource  = "https://github.com/nodecode-ai/nodecode"
	maxSidecarBytes      = 4096
)

// ReleaseAsset is one upstream Nodecode archive pinned by this build.
type ReleaseAsset struct {
	Platform      string
	Archive       string
	Name          string
	SidecarName   string
	Size          int64
	SHA256        string
	SidecarSHA256 string
}

// Release is the reviewed Nodecode release inventory. Mimi may only run a
// distribution whose files were installed from these verified assets.
type Release struct {
	Version          string
	Commit           string
	License          string
	Source           string
	AttributionFiles []string
	Assets           []ReleaseAsset
}

// PinnedRelease returns a copy of the reviewed upstream release inventory.
func PinnedRelease() Release {
	assets := make([]ReleaseAsset, len(pinnedAssets))
	copy(assets, pinnedAssets)
	return Release{
		Version:          pinnedReleaseVersion,
		Commit:           pinnedReleaseCommit,
		License:          pinnedReleaseLicense,
		Source:           pinnedReleaseSource,
		AttributionFiles: []string{"LICENSE", "NOTICE"},
		Assets:           assets,
	}
}

// AssetFor selects the pinned archive for a GOOS/GOARCH pair. Unsupported
// platforms report false so callers can fail closed.
func (r Release) AssetFor(goos, goarch string) (ReleaseAsset, bool) {
	platform := goos + "/" + goarch
	for _, asset := range r.Assets {
		if asset.Platform == platform {
			return asset, true
		}
	}
	return ReleaseAsset{}, false
}

// VerifyArchive checks a downloaded release archive against the pinned size
// and digest. It never extracts the archive.
func VerifyArchive(path string, asset ReleaseAsset) error {
	if asset.Size <= 0 {
		return errors.New("pinned Nodecode release asset has no size")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("read Nodecode release archive: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("Nodecode release archive is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open Nodecode release archive: %w", err)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat Nodecode release archive: %w", err)
	}
	if !os.SameFile(info, opened) {
		return errors.New("Nodecode release archive changed while verifying")
	}
	if opened.Size() != asset.Size {
		return fmt.Errorf("Nodecode release archive size = %d, want %d", opened.Size(), asset.Size)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("hash Nodecode release archive: %w", err)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if !sameDigest(actual, asset.SHA256) {
		return fmt.Errorf("Nodecode release archive sha256 = %s, want %s", actual, asset.SHA256)
	}
	return nil
}

// VerifySidecar checks the release's .sha256 sidecar against the pinned digest
// of the sidecar itself and the archive it names.
func VerifySidecar(path string, asset ReleaseAsset) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("read Nodecode release sidecar: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("Nodecode release sidecar is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open Nodecode release sidecar: %w", err)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat Nodecode release sidecar: %w", err)
	}
	if !os.SameFile(info, opened) {
		return errors.New("Nodecode release sidecar changed while verifying")
	}
	if opened.Size() <= 0 || opened.Size() > maxSidecarBytes {
		return errors.New("Nodecode release sidecar has an unexpected size")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSidecarBytes+1))
	if err != nil {
		return fmt.Errorf("read Nodecode release sidecar: %w", err)
	}
	if len(data) == 0 || len(data) > maxSidecarBytes {
		return errors.New("Nodecode release sidecar has an unexpected size")
	}
	sum := sha256.Sum256(data)
	actualSidecar := hex.EncodeToString(sum[:])
	if !sameDigest(actualSidecar, asset.SidecarSHA256) {
		return fmt.Errorf("Nodecode release sidecar sha256 = %s, want %s", actualSidecar, asset.SidecarSHA256)
	}

	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			lines = append(lines, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("parse Nodecode release sidecar: %w", err)
	}
	if len(lines) != 1 {
		return errors.New("Nodecode release sidecar must contain exactly one checksum line")
	}
	fields := strings.Fields(lines[0])
	if len(fields) != 2 {
		return errors.New("Nodecode release sidecar has an unexpected checksum format")
	}
	digest, filename := fields[0], strings.TrimPrefix(fields[1], "*")
	if !sameDigest(digest, asset.SHA256) {
		return fmt.Errorf("Nodecode release sidecar digest = %s, want %s", digest, asset.SHA256)
	}
	if filename != asset.Name {
		return fmt.Errorf("Nodecode release sidecar names %q, want %q", filename, asset.Name)
	}
	return nil
}

func sameDigest(left, right string) bool {
	left = strings.ToLower(strings.TrimSpace(left))
	right = strings.ToLower(strings.TrimSpace(right))
	if len(left) != sha256.Size*2 || len(right) != sha256.Size*2 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

var pinnedAssets = []ReleaseAsset{
	{
		Platform:      "windows/amd64",
		Archive:       "zip",
		Name:          "nodecode-4512b74b2-x86_64-windows.zip",
		SidecarName:   "nodecode-4512b74b2-x86_64-windows.zip.sha256",
		Size:          32891952,
		SHA256:        "725e86bbd2e29c8d2f3ff62bac2d1596905d40d0dc1cb24f4e29118607651a3e",
		SidecarSHA256: "953a307be2d103ac4b738a851fe81fc28242fc7d2bf4ce25c44ba7c1cf388d4b",
	},
	{
		Platform:      "linux/amd64",
		Archive:       "tar.gz",
		Name:          "nodecode-4512b74b2-x86_64-linux.tar.gz",
		SidecarName:   "nodecode-4512b74b2-x86_64-linux.tar.gz.sha256",
		Size:          32132329,
		SHA256:        "68777dc33e811353afdc667fd7c0fe95d3678704437db77636db594037720ea0",
		SidecarSHA256: "8eb18cd125caa7c97ba7f301eb90ae723d268ba5bc214d2e5d5d1c044172df6f",
	},
	{
		Platform:      "darwin/amd64",
		Archive:       "tar.gz",
		Name:          "nodecode-4512b74b2-x86_64-darwin.tar.gz",
		SidecarName:   "nodecode-4512b74b2-x86_64-darwin.tar.gz.sha256",
		Size:          34366945,
		SHA256:        "f121895f6c6d75a4dda633043ceec917a549e38198508ae019c21f01c2a6c0b6",
		SidecarSHA256: "e51ec9ab80d60b06e551734548be66e43166a72af52f56ed1050a77edb94b757",
	},
	{
		Platform:      "darwin/arm64",
		Archive:       "tar.gz",
		Name:          "nodecode-4512b74b2-arm64-darwin.tar.gz",
		SidecarName:   "nodecode-4512b74b2-arm64-darwin.tar.gz.sha256",
		Size:          34177498,
		SHA256:        "f0ab43f3cb5d821a351eaa214004a1161208832fbb8def9a28ee73c91ff081d4",
		SidecarSHA256: "8e7174eb537049506104168be3df291dcffadc4d8e4e40f4049f05ab04ea5282",
	},
}

// SupportedPlatform reports whether the pinned release has an archive for the
// running host. Unsupported platforms must not launch Nodecode.
func SupportedPlatform() bool {
	_, ok := PinnedRelease().AssetFor(runtime.GOOS, runtime.GOARCH)
	return ok
}
