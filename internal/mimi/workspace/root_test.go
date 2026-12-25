package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRootListsAndReadsOnlyAllowedTextFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0o700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Hello Mimi"), 0o600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=x"), 0o600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "secret.pem"), []byte("secret"), 0o600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "image.png"), []byte("binary"), 0o600); err != nil { t.Fatal(err) }
	root, err := Open(dir)
	if err != nil { t.Fatal(err) }
	defer root.Close()

	entries, err := root.List(".")
	if err != nil { t.Fatal(err) }
	found := map[string]bool{}
	for _, entry := range entries { found[entry.Name] = true }
	if !found["README.md"] || !found["docs"] { t.Fatalf("expected normal files and directories, got %#v", entries) }
	for _, blocked := range []string{".env", "secret.pem"} {
		if found[blocked] { t.Fatalf("sensitive path %q was listed", blocked) }
	}
	if _, err := root.Read("README.md"); err != nil { t.Fatalf("read text file: %v", err) }
	for _, name := range []string{"image.png", ".env", "secret.pem"} {
		if _, err := root.Read(name); !errors.Is(err, ErrNotText) { t.Fatalf("Read(%q) error = %v, want ErrNotText", name, err) }
	}
}

func TestRootRejectsTraversalAndHiddenSegments(t *testing.T) {
	root, err := Open(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer root.Close()
	for _, name := range []string{"../outside.md", "a/../../outside.md", "/etc/passwd", ".git/config", "folder/.env", "C:/Windows/win.ini", ".."} {
		if _, err := root.Read(name); !errors.Is(err, ErrPathRejected) { t.Fatalf("Read(%q) error = %v, want ErrPathRejected", name, err) }
	}
	if _, err := root.List("../"); !errors.Is(err, ErrPathRejected) { t.Fatalf("List traversal error = %v", err) }
}

func TestRootRejectsSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	inside := filepath.Join(base, "inside")
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(inside, 0o700); err != nil { t.Fatal(err) }
	if err := os.Mkdir(outside, 0o700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(outside, "private.md"), []byte("private"), 0o600); err != nil { t.Fatal(err) }
	link := filepath.Join(inside, "escape")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS == "windows" { t.Skipf("symlink creation unavailable: %v", err) }
		t.Fatal(err)
	}
	root, err := Open(inside)
	if err != nil { t.Fatal(err) }
	defer root.Close()
	if _, err := root.Read("escape/private.md"); err == nil { t.Fatal("read through external symlink succeeded") }
	entries, err := root.List(".")
	if err != nil { t.Fatal(err) }
	for _, entry := range entries {
		if entry.Name == "escape" && entry.Directory { t.Fatal("symlink was exposed as a directory") }
	}
}

func TestOpenRequiresExistingAbsoluteDirectory(t *testing.T) {
	if _, err := Open("relative/path"); !errors.Is(err, ErrInvalidRoot) { t.Fatalf("Open relative path error = %v", err) }
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil { t.Fatal(err) }
	if _, err := Open(file); !errors.Is(err, ErrInvalidRoot) { t.Fatalf("Open file error = %v", err) }
}

func TestReadRejectsOversizedFiles(t *testing.T) {
	dir := t.TempDir()
	content := make([]byte, MaxPreviewBytes+1)
	if err := os.WriteFile(filepath.Join(dir, "large.txt"), content, 0o600); err != nil { t.Fatal(err) }
	root, err := Open(dir)
	if err != nil { t.Fatal(err) }
	defer root.Close()
	if _, err := root.Read("large.txt"); !errors.Is(err, ErrTooLarge) { t.Fatalf("Read oversized file error = %v", err) }
}
