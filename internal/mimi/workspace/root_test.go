package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRootListsAndReadsOnlyAllowedTextFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Hello Mimi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.pem"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "image.png"), []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	entries, err := root.List(".")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, entry := range entries {
		found[entry.Name] = true
	}
	if !found["README.md"] || !found["docs"] {
		t.Fatalf("expected normal files and directories, got %#v", entries)
	}
	for _, blocked := range []string{".env", "secret.pem"} {
		if found[blocked] {
			t.Fatalf("sensitive path %q was listed", blocked)
		}
	}
	if _, err := root.Read("README.md"); err != nil {
		t.Fatalf("read text file: %v", err)
	}
	for _, name := range []string{"image.png", ".env", "secret.pem"} {
		if _, err := root.Read(name); !errors.Is(err, ErrNotText) {
			t.Fatalf("Read(%q) error = %v, want ErrNotText", name, err)
		}
	}
}

func TestRootRejectsTraversalAndHiddenSegments(t *testing.T) {
	root, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, name := range []string{"../outside.md", "a/../../outside.md", "/etc/passwd", ".git/config", "folder/.env", "C:/Windows/win.ini", `C:\\Windows\\win.ini`, `\\\\server\\share\\secret.txt`, ".."} {
		if _, err := root.Read(name); !errors.Is(err, ErrPathRejected) {
			t.Fatalf("Read(%q) error = %v, want ErrPathRejected", name, err)
		}
	}
	if _, err := root.List("../"); !errors.Is(err, ErrPathRejected) {
		t.Fatalf("List traversal error = %v", err)
	}
}

func TestRootRejectsSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	inside := filepath.Join(base, "inside")
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "private.md"), []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(inside, "escape")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		t.Fatal(err)
	}
	root, err := Open(inside)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := root.Read("escape/private.md"); err == nil {
		t.Fatal("read through external symlink succeeded")
	}
	entries, err := root.List(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name == "escape" && entry.Directory {
			t.Fatal("symlink was exposed as a directory")
		}
	}
}

func TestRootRejectsInternalSymlinksAndHiddenTargetAliases(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation may require elevated Windows permissions")
	}
	dir := t.TempDir()
	hidden := filepath.Join(dir, ".private")
	if err := os.Mkdir(hidden, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hidden, "private.md"), []byte("private content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hidden, filepath.Join(dir, "docs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(hidden, "private.md"), filepath.Join(dir, "README-link.md")); err != nil {
		t.Fatal(err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if _, err := root.Read("docs/private.md"); !errors.Is(err, ErrPathRejected) {
		t.Fatalf("Read through internal directory symlink error = %v, want ErrPathRejected", err)
	}
	if _, err := root.List("docs"); !errors.Is(err, ErrPathRejected) {
		t.Fatalf("List through internal directory symlink error = %v, want ErrPathRejected", err)
	}
	if _, err := root.Read("README-link.md"); !errors.Is(err, ErrPathRejected) {
		t.Fatalf("Read through final symlink alias error = %v, want ErrPathRejected", err)
	}
}

func TestRootAllowsSafeProjectMetadata(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		".gitignore":               "dist/\n",
		".editorconfig":            "root = true\n",
		".github/workflows/ci.yml": "name: CI\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	entries, err := root.List(".")
	if err != nil {
		t.Fatal(err)
	}
	visible := map[string]bool{}
	for _, entry := range entries {
		visible[entry.Name] = true
	}
	if !visible[".gitignore"] || !visible[".editorconfig"] || !visible[".github"] {
		t.Fatalf("safe project metadata missing from listing: %#v", entries)
	}
	if _, err := root.Read(".github/workflows/ci.yml"); err != nil {
		t.Fatalf("read safe workflow metadata: %v", err)
	}
}

func TestOpenedRootDetectsOrdinaryDirectoryReplacement(t *testing.T) {
	base := t.TempDir()
	original := filepath.Join(base, "workspace")
	moved := filepath.Join(base, "workspace-original")
	if err := os.Mkdir(original, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := Open(original)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := os.Rename(original, moved); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("the platform does not allow renaming an open directory handle: %v", err)
		}
		t.Fatal(err)
	}
	if err := os.Mkdir(original, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := root.ValidateCanonical(); !errors.Is(err, ErrInvalidRoot) {
		t.Fatalf("ValidateCanonical after directory replacement error = %v, want ErrInvalidRoot", err)
	}
}

func TestOpenCanonicalRejectsRootReplacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory symlink replacement requires elevated developer-mode permissions on some Windows hosts")
	}
	base := t.TempDir()
	original := filepath.Join(base, "workspace")
	replacement := filepath.Join(base, "replacement")
	moved := filepath.Join(base, "workspace-original")
	if err := os.Mkdir(original, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(replacement, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := Open(original)
	if err != nil {
		t.Fatal(err)
	}
	canonical := root.Path()
	_ = root.Close()

	if err := os.Rename(original, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(replacement, original); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenCanonical(canonical); !errors.Is(err, ErrInvalidRoot) {
		t.Fatalf("OpenCanonical after root replacement error = %v, want ErrInvalidRoot", err)
	}
}

func TestRootListCapsVisibleEntries(t *testing.T) {
	dir := t.TempDir()
	for index := 0; index < MaxDirectoryEntries+40; index++ {
		name := filepath.Join(dir, fmt.Sprintf("file-%04d.md", index))
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	entries, err := root.List(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != MaxDirectoryEntries {
		t.Fatalf("listed %d entries, want cap %d", len(entries), MaxDirectoryEntries)
	}
}

func TestSearchFindsNestedProjectFilesAndSkipsSensitivePaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".github", "workflows", "ci.yml"), []byte("name: deploy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte("Use the deploy workflow for releases.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DEPLOY_TOKEN=should-not-be-indexed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	report, err := root.Search(context.Background(), "deploy")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(report.Results) != 2 || report.FilesScanned != 2 {
		t.Fatalf("search report = %+v, want two matching source files", report)
	}
	if report.Results[0].Path != ".github/workflows/ci.yml" || report.Results[0].Line != 1 {
		t.Fatalf("first search result = %+v", report.Results[0])
	}
	for _, result := range report.Results {
		if strings.Contains(result.Path, ".env") || strings.Contains(result.Snippet, "should-not-be-indexed") {
			t.Fatalf("sensitive path appeared in search results: %+v", result)
		}
	}
}

func TestSearchRejectsShortAndOversizedQueries(t *testing.T) {
	root, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, query := range []string{"", " ", "x", strings.Repeat("a", 121)} {
		if _, err := root.Search(context.Background(), query); !errors.Is(err, ErrInvalidSearchQuery) {
			t.Fatalf("Search(%q) error = %v, want ErrInvalidSearchQuery", query, err)
		}
	}
}

func TestOpenRequiresExistingAbsoluteDirectory(t *testing.T) {
	if _, err := Open("relative/path"); !errors.Is(err, ErrInvalidRoot) {
		t.Fatalf("Open relative path error = %v", err)
	}
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(file); !errors.Is(err, ErrInvalidRoot) {
		t.Fatalf("Open file error = %v", err)
	}
}

func TestReadRejectsOversizedFiles(t *testing.T) {
	dir := t.TempDir()
	content := make([]byte, MaxPreviewBytes+1)
	if err := os.WriteFile(filepath.Join(dir, "large.txt"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := root.Read("large.txt"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Read oversized file error = %v", err)
	}
}

func TestTextFileAcceptsBuildFileVariants(t *testing.T) {
	for name, want := range map[string]bool{
		"Modelfile": true, "Modelfile.architect": true, "Dockerfile.dev": true,
		"Makefile.windows": true, "LICENSE": true, "core.lisp": true,
		"Dockerfile.env": false, "Makefile.prod.env": false, "id_rsa": false, "image.png": false,
	} {
		if got := textFile(name); got != want {
			t.Errorf("textFile(%q) = %v, want %v", name, got, want)
		}
	}
}
