// Package workspace provides read-only, root-confined filesystem access for Mimi.
package workspace

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrInvalidRoot  = errors.New("workspace root must be an existing absolute directory")
	ErrPathRejected = errors.New("workspace path is outside the authorized root or is not allowed")
	ErrNotText      = errors.New("file is not an allowed text file")
	ErrTooLarge     = errors.New("file exceeds the workspace preview limit")
)

const (
	MaxPreviewBytes         = 1 << 20
	MaxDirectoryEntries     = 500
	MaxDirectoryScanEntries = 2000
)

type Entry struct {
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	Directory   bool      `json:"directory"`
	Symlink     bool      `json:"symlink"`
	Previewable bool      `json:"previewable"`
	Size        int64     `json:"size"`
	ModifiedAt  time.Time `json:"modified_at"`
}

type File struct {
	Path       string    `json:"path"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
	Content    string    `json:"content"`
}

// Root is an operating-system directory handle. os.Root confines all later
// operations to that directory, including traversals through symlinks.
type Root struct {
	path string
	root *os.Root
}

func Open(path string) (*Root, error) {
	return openRoot(path, false)
}

// OpenCanonical refuses a configured root whose directory or any path component
// has since been replaced by a symlink. It is used on every request after the
// initial user grant has stored the canonical path.
func OpenCanonical(path string) (*Root, error) {
	return openRoot(path, true)
}

func openRoot(path string, requireCanonical bool) (*Root, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return nil, ErrInvalidRoot
	}
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRoot, err)
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRoot, err)
	}
	if requireCanonical && !samePath(absolute, canonical) {
		return nil, fmt.Errorf("%w: configured workspace root changed", ErrInvalidRoot)
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return nil, ErrInvalidRoot
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return nil, fmt.Errorf("open authorized workspace: %w", err)
	}
	return &Root{path: canonical, root: root}, nil
}

func samePath(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (r *Root) Path() string { return r.path }

func (r *Root) Close() error {
	if r == nil || r.root == nil {
		return nil
	}
	return r.root.Close()
}

func cleanRelativePath(value string, allowRoot bool) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "." {
		if allowRoot {
			return ".", nil
		}
		return "", ErrPathRejected
	}
	if strings.ContainsRune(value, 0) || filepath.IsAbs(value) || filepath.VolumeName(value) != "" {
		return "", ErrPathRejected
	}
	value = filepath.Clean(filepath.FromSlash(value))
	if !filepath.IsLocal(value) || value == ".." {
		return "", ErrPathRejected
	}
	for _, part := range strings.Split(filepath.ToSlash(value), "/") {
		if part == "" || part == "." || part == ".." || (strings.HasPrefix(part, ".") && !allowedHiddenName(part)) || blockedName(part) {
			return "", ErrPathRejected
		}
	}
	return value, nil
}

func allowedHiddenName(name string) bool {
	switch strings.ToLower(name) {
	case ".github", ".vscode", ".idea", ".gitignore", ".gitattributes",
		".gitmodules", ".editorconfig", ".dockerignore", ".mailmap":
		return true
	default:
		return false
	}
}

func blockedName(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".hg", ".svn", ".ssh", ".aws", ".azure", ".gnupg",
		"node_modules", ".next", ".nuxt", ".turbo", ".cache", "vendor",
		"secrets", "credentials", "credential", "auth.json", ".env",
		".npmrc", ".pypirc", ".git-credentials":
		return true
	}
	lower := strings.ToLower(name)
	for _, suffix := range []string{".pem", ".key", ".p12", ".pfx", ".keystore", ".kdbx"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

func textFile(name string) bool {
	base := strings.ToLower(filepath.Base(name))
	switch base {
	case "dockerfile", "containerfile", "makefile", "justfile", "cmakelists.txt",
		".gitignore", ".gitattributes", ".gitmodules", ".editorconfig", ".dockerignore", ".mailmap":
		return true
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".md", ".mdx", ".txt", ".rst", ".adoc", ".go", ".mod", ".sum", ".rs",
		".py", ".js", ".jsx", ".ts", ".tsx", ".json", ".jsonc", ".yaml", ".yml",
		".toml", ".xml", ".html", ".htm", ".css", ".scss", ".sass", ".sql",
		".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".c", ".h", ".cc",
		".cpp", ".hpp", ".java", ".kt", ".cs", ".swift", ".rb", ".php",
		".vue", ".svelte", ".make", ".mk", ".ini", ".conf", ".cfg",
		".properties", ".graphql", ".proto", ".tf", ".dockerfile":
		return true
	default:
		return false
	}
}

func (r *Root) List(relative string) ([]Entry, error) {
	if r == nil || r.root == nil {
		return nil, ErrInvalidRoot
	}
	clean, err := cleanRelativePath(relative, true)
	if err != nil {
		return nil, err
	}
	directory, err := r.root.Open(clean)
	if err != nil {
		return nil, fmt.Errorf("open workspace directory: %w", err)
	}
	defer directory.Close()

	result := make([]Entry, 0, MaxDirectoryEntries)
	scanned := 0
	for len(result) < MaxDirectoryEntries && scanned < MaxDirectoryScanEntries {
		batch, readErr := directory.ReadDir(128)
		for _, item := range batch {
			scanned++
			name := item.Name()
			if (strings.HasPrefix(name, ".") && !allowedHiddenName(name)) || blockedName(name) {
				continue
			}
			info, infoErr := item.Info()
			if infoErr != nil {
				continue
			}
			symlink := info.Mode()&os.ModeSymlink != 0
			rel := name
			if clean != "." {
				rel = filepath.ToSlash(filepath.Join(clean, name))
			}
			entry := Entry{
				Name: name, Path: rel, Directory: info.IsDir() && !symlink,
				Symlink: symlink, Previewable: !symlink && info.Mode().IsRegular() && textFile(name),
				Size: info.Size(), ModifiedAt: info.ModTime().UTC(),
			}
			result = append(result, entry)
			if len(result) >= MaxDirectoryEntries || scanned >= MaxDirectoryScanEntries {
				break
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return nil, fmt.Errorf("read workspace directory: %w", readErr)
		}
	}
	return result, nil
}

func (r *Root) Read(relative string) (File, error) {
	if r == nil || r.root == nil {
		return File{}, ErrInvalidRoot
	}
	clean, err := cleanRelativePath(relative, false)
	if err != nil {
		return File{}, err
	}
	if !textFile(filepath.Base(clean)) {
		return File{}, ErrNotText
	}
	file, err := r.root.Open(clean)
	if err != nil {
		return File{}, fmt.Errorf("open workspace file: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return File{}, fmt.Errorf("stat workspace file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return File{}, ErrNotText
	}
	if info.Size() > MaxPreviewBytes {
		return File{}, ErrTooLarge
	}
	content, err := io.ReadAll(io.LimitReader(file, MaxPreviewBytes+1))
	if err != nil {
		return File{}, fmt.Errorf("read workspace file: %w", err)
	}
	if len(content) > MaxPreviewBytes {
		return File{}, ErrTooLarge
	}
	if !utf8.Valid(content) || strings.IndexByte(string(content), 0) >= 0 {
		return File{}, ErrNotText
	}
	return File{
		Path: filepath.ToSlash(clean), Size: info.Size(),
		ModifiedAt: info.ModTime().UTC(), Content: string(content),
	}, nil
}
