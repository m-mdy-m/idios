// Package workspace provides root-confined filesystem access for Mimi. Callers
// that change files must get the user's approval first (internal/mimi/action).
package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrInvalidRoot        = errors.New("workspace root must be an existing absolute directory")
	ErrPathRejected       = errors.New("workspace path is outside the authorized root or is not allowed")
	ErrNotText            = errors.New("file is not an allowed text file")
	ErrTooLarge           = errors.New("file exceeds the workspace preview limit")
	ErrInvalidSearchQuery = errors.New("workspace search query must contain 2 to 120 characters")
)

const (
	MaxPreviewBytes         = 1 << 20
	MaxDirectoryEntries     = 500
	MaxDirectoryScanEntries = 2000
	MaxSearchFiles          = 500
	MaxSearchDirectories    = 200
	MaxSearchResults        = 50
	MaxSearchFileBytes      = 256 << 10
	MaxSearchTotalBytes     = 32 << 20
	MaxSearchDepth          = 8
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

type SearchResult struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
}

type SearchReport struct {
	Query        string         `json:"query"`
	Results      []SearchResult `json:"results"`
	FilesScanned int            `json:"files_scanned"`
	Truncated    bool           `json:"truncated"`
}

type searchDirectory struct {
	path  string
	depth int
}

// Root is an operating-system directory handle. os.Root confines all later
// operations to that directory, including traversals through symlinks.
type Root struct {
	path string
	root *os.Root
	info os.FileInfo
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

	// Pin the user-selected directory before resolving its canonical spelling.
	// Opening a second handle after EvalSymlinks and comparing both handles
	// closes the race where the path is swapped between resolution and open.
	selectedRoot, err := os.OpenRoot(absolute)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRoot, err)
	}
	selectedInfo, err := statRoot(selectedRoot)
	if err != nil {
		_ = selectedRoot.Close()
		return nil, fmt.Errorf("%w: %v", ErrInvalidRoot, err)
	}

	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		_ = selectedRoot.Close()
		return nil, fmt.Errorf("%w: %v", ErrInvalidRoot, err)
	}
	if requireCanonical && !samePath(absolute, canonical) {
		_ = selectedRoot.Close()
		return nil, fmt.Errorf("%w: configured workspace root changed", ErrInvalidRoot)
	}

	canonicalRoot, err := os.OpenRoot(canonical)
	if err != nil {
		_ = selectedRoot.Close()
		return nil, fmt.Errorf("open authorized workspace: %w", err)
	}
	canonicalInfo, err := statRoot(canonicalRoot)
	_ = selectedRoot.Close()
	if err != nil || !os.SameFile(selectedInfo, canonicalInfo) {
		_ = canonicalRoot.Close()
		return nil, fmt.Errorf("%w: workspace path changed while it was being opened", ErrInvalidRoot)
	}
	return &Root{path: canonical, root: canonicalRoot, info: canonicalInfo}, nil
}

func statRoot(root *os.Root) (os.FileInfo, error) {
	directory, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	info, statErr := directory.Stat()
	closeErr := directory.Close()
	if statErr != nil {
		return nil, statErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if !info.IsDir() {
		return nil, ErrInvalidRoot
	}
	return info, nil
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

// ValidateCanonical verifies that the granted path still resolves to the same
// directory object opened by this Root. This catches symlink/junction swaps and
// replacement of the directory while the open handle remains pinned.
func (r *Root) ValidateCanonical() error {
	if r == nil || r.root == nil || r.info == nil {
		return ErrInvalidRoot
	}
	resolved, err := filepath.EvalSymlinks(r.path)
	if err != nil || !samePath(r.path, resolved) {
		return fmt.Errorf("%w: configured workspace path changed", ErrInvalidRoot)
	}
	currentRoot, err := os.OpenRoot(r.path)
	if err != nil {
		return fmt.Errorf("%w: configured workspace directory is no longer available", ErrInvalidRoot)
	}
	defer currentRoot.Close()
	current, err := statRoot(currentRoot)
	if err != nil || !os.SameFile(r.info, current) {
		return fmt.Errorf("%w: configured workspace directory was replaced", ErrInvalidRoot)
	}
	return nil
}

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
	if strings.ContainsRune(value, 0) {
		return "", ErrPathRejected
	}
	// Interpret both slash styles portably so Windows drive/UNC paths are
	// rejected even when the server is running on Linux or macOS.
	value = strings.ReplaceAll(value, "\\", "/")
	if filepath.IsAbs(value) || filepath.VolumeName(value) != "" ||
		(len(value) >= 2 && ((value[0] >= 'A' && value[0] <= 'Z') || (value[0] >= 'a' && value[0] <= 'z')) && value[1] == ':') {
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

// readableTextFile includes extracted document formats. RTF is read-only:
// textFile still controls what Mimi may write.
func readableTextFile(name string) bool {
	return textFile(name) || strings.EqualFold(filepath.Ext(name), ".rtf")
}

func textFile(name string) bool {
	base := strings.ToLower(filepath.Base(name))
	// Build files often carry a variant suffix, such as Modelfile.architect or
	// Dockerfile.dev.
	if stem, variant, found := strings.Cut(base, "."); found && variant != "env" && !strings.HasSuffix(variant, ".env") {
		switch stem {
		case "dockerfile", "containerfile", "makefile", "modelfile":
			return true
		}
	}
	switch base {
	case "dockerfile", "containerfile", "makefile", "justfile", "cmakelists.txt",
		"modelfile", "license", "readme", "changelog", "notice", "procfile",
		"jenkinsfile", "vagrantfile", "gemfile", "rakefile",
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
		".properties", ".graphql", ".proto", ".tf", ".dockerfile",
		".lisp", ".asd", ".el", ".clj", ".lua", ".dart", ".scala", ".ex", ".exs",
		".zig", ".nix", ".astro", ".gradle", ".cmake", ".work":
		return true
	default:
		return false
	}
}

// openDirectoryRoot walks every path component without following symlinks.
// Each directory is opened relative to the already pinned parent handle and
// compared with the preceding Lstat result to reject replacement races.
func openDirectoryRoot(root *os.Root, relative string) (*os.Root, error) {
	if root == nil {
		return nil, ErrInvalidRoot
	}
	clean, err := cleanRelativePath(relative, true)
	if err != nil {
		return nil, err
	}
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, fmt.Errorf("open workspace root handle: %w", err)
	}
	if clean == "." {
		return current, nil
	}
	for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
		info, statErr := current.Lstat(part)
		if statErr != nil {
			_ = current.Close()
			return nil, fmt.Errorf("inspect workspace directory: %w", statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			_ = current.Close()
			return nil, ErrPathRejected
		}
		next, openErr := current.OpenRoot(part)
		if openErr != nil {
			_ = current.Close()
			return nil, fmt.Errorf("open workspace directory: %w", openErr)
		}
		openedInfo, statErr := next.Stat(".")
		if statErr != nil || !openedInfo.IsDir() || !os.SameFile(info, openedInfo) {
			_ = next.Close()
			_ = current.Close()
			return nil, fmt.Errorf("%w: directory changed while it was being opened", ErrPathRejected)
		}
		_ = current.Close()
		current = next
	}
	return current, nil
}

func (r *Root) List(relative string) ([]Entry, error) {
	if r == nil || r.root == nil {
		return nil, ErrInvalidRoot
	}
	clean, err := cleanRelativePath(relative, true)
	if err != nil {
		return nil, err
	}
	directoryRoot, err := openDirectoryRoot(r.root, clean)
	if err != nil {
		return nil, err
	}
	defer directoryRoot.Close()
	directory, err := directoryRoot.Open(".")
	if err != nil {
		return nil, fmt.Errorf("open workspace directory handle: %w", err)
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
			// Stat relative to the pinned os.Root, not the process working
			// directory. DirEntry.Info may not retain the root handle's scope.
			info, infoErr := directoryRoot.Lstat(name)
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
				Symlink: symlink, Previewable: !symlink && info.Mode().IsRegular() && readableTextFile(name),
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
	// A directly selected credential or key file is an unsupported file type,
	// while a path that traverses a blocked directory remains a path violation.
	trimmed := strings.TrimSpace(relative)
	if !strings.ContainsAny(trimmed, `/\\`) && blockedName(trimmed) {
		return File{}, ErrNotText
	}
	clean, err := cleanRelativePath(relative, false)
	if err != nil {
		return File{}, err
	}
	if !readableTextFile(filepath.Base(clean)) {
		return File{}, ErrNotText
	}
	parts := strings.Split(filepath.ToSlash(clean), "/")
	parentPath := strings.Join(parts[:len(parts)-1], "/")
	if parentPath == "" {
		parentPath = "."
	}
	parent, err := openDirectoryRoot(r.root, parentPath)
	if err != nil {
		return File{}, err
	}
	defer parent.Close()
	leaf := parts[len(parts)-1]
	pathInfo, err := parent.Lstat(leaf)
	if err != nil {
		return File{}, fmt.Errorf("inspect workspace file: %w", err)
	}
	if pathInfo.Mode()&os.ModeSymlink != 0 {
		return File{}, ErrPathRejected
	}
	if !pathInfo.Mode().IsRegular() {
		return File{}, ErrNotText
	}
	file, err := parent.Open(leaf)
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
	if !os.SameFile(pathInfo, info) {
		return File{}, fmt.Errorf("%w: file changed while it was being opened", ErrPathRejected)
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
	text := string(content)
	if strings.EqualFold(filepath.Ext(clean), ".rtf") {
		extracted, ok := extractRTF(text)
		if !ok {
			return File{}, ErrNotText
		}
		text = extracted
	}
	return File{
		Path: filepath.ToSlash(clean), Size: info.Size(),
		ModifiedAt: info.ModTime().UTC(), Content: text,
	}, nil
}

func (r *Root) Search(ctx context.Context, query string) (SearchReport, error) {
	query = strings.TrimSpace(query)
	runes := utf8.RuneCountInString(query)
	if runes < 2 || runes > 120 {
		return SearchReport{}, ErrInvalidSearchQuery
	}
	if r == nil || r.root == nil {
		return SearchReport{}, ErrInvalidRoot
	}

	report := SearchReport{
		Query:   query,
		Results: make([]SearchResult, 0, MaxSearchResults),
	}
	needle := strings.ToLower(query)
	queue := []searchDirectory{{path: ".", depth: 0}}
	totalBytes := 0
	directoriesScanned := 0

	for len(queue) > 0 && report.FilesScanned < MaxSearchFiles && len(report.Results) < MaxSearchResults {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		// Keep the pending directory work ordered by full relative path.
		// This makes traversal deterministic and visits nested project metadata
		// (for example .github/workflows) before later sibling paths such as docs/.
		sort.Slice(queue, func(i, j int) bool { return queue[i].path < queue[j].path })
		if directoriesScanned >= MaxSearchDirectories {
			report.Truncated = true
			break
		}
		current := queue[0]
		queue = queue[1:]
		directoriesScanned++

		directoryRoot, err := openDirectoryRoot(r.root, current.path)
		if err != nil {
			continue
		}
		directory, err := directoryRoot.Open(".")
		if err != nil {
			_ = directoryRoot.Close()
			continue
		}
		// Read a bounded number of entries, then sort them before traversing.
		// os.File.ReadDir returns filesystem enumeration order, which differs
		// across platforms and otherwise makes search results nondeterministic.
		entries := make([]os.DirEntry, 0, 128)
		for len(entries) < MaxDirectoryScanEntries {
			remaining := MaxDirectoryScanEntries - len(entries)
			batchSize := 128
			if remaining < batchSize {
				batchSize = remaining
			}
			batch, readErr := directory.ReadDir(batchSize)
			entries = append(entries, batch...)
			if readErr != nil {
				if !errors.Is(readErr, io.EOF) {
					_ = directory.Close()
					_ = directoryRoot.Close()
					return report, fmt.Errorf("search workspace directory: %w", readErr)
				}
				break
			}
			if len(batch) == 0 {
				break
			}
		}
		if len(entries) == MaxDirectoryScanEntries {
			report.Truncated = true
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})
		for _, item := range entries {
			if err := ctx.Err(); err != nil {
				_ = directory.Close()
				_ = directoryRoot.Close()
				return report, err
			}
			name := item.Name()
			if (strings.HasPrefix(name, ".") && !allowedHiddenName(name)) || blockedName(name) {
				continue
			}
			// Stat through the pinned directory root to preserve its path
			// boundary and reject a symlink introduced after ReadDir.
			info, infoErr := directoryRoot.Lstat(name)
			if infoErr != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			relative := name
			if current.path != "." {
				relative = filepath.ToSlash(filepath.Join(current.path, name))
			}
			if info.IsDir() {
				if current.depth < MaxSearchDepth && len(queue)+directoriesScanned < MaxSearchDirectories {
					queue = append(queue, searchDirectory{path: relative, depth: current.depth + 1})
				} else if current.depth < MaxSearchDepth {
					report.Truncated = true
				}
				continue
			}
			if !info.Mode().IsRegular() || !readableTextFile(name) {
				continue
			}
			if info.Size() > MaxSearchFileBytes || totalBytes+int(info.Size()) > MaxSearchTotalBytes {
				report.Truncated = true
				continue
			}
			file, readErr := r.Read(relative)
			if readErr != nil {
				continue
			}
			report.FilesScanned++
			totalBytes += len(file.Content)
			lines := strings.Split(file.Content, "\n")
			for lineNumber, line := range lines {
				if !strings.Contains(strings.ToLower(line), needle) {
					continue
				}
				snippet := strings.TrimSpace(line)
				if len(snippet) > 240 {
					snippet = snippet[:237] + "..."
				}
				report.Results = append(report.Results, SearchResult{
					Path: file.Path, Line: lineNumber + 1, Snippet: snippet,
				})
				if len(report.Results) >= MaxSearchResults {
					report.Truncated = true
					break
				}
			}
			if len(report.Results) >= MaxSearchResults || report.FilesScanned >= MaxSearchFiles || totalBytes >= MaxSearchTotalBytes {
				report.Truncated = true
				break
			}
		}
		_ = directory.Close()
		_ = directoryRoot.Close()
		if report.FilesScanned >= MaxSearchFiles || totalBytes >= MaxSearchTotalBytes {
			report.Truncated = true
			break
		}
	}
	return report, nil
}
