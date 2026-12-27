package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"idios/internal/mimi/knowledge"
	"idios/internal/mimi/workspace"
)

// version changes when analysis changes, so old caches are rebuilt.
const version = 2

// Record is one indexed file.
type Record struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Analysis
}

// Map is what is known about one folder at one moment.
type Map struct {
	Version   int               `json:"version"`
	Directory string            `json:"directory"`
	Extracted time.Time         `json:"extracted"`
	Coverage  Coverage          `json:"coverage"`
	Files     map[string]Record `json:"files"`
	Facts     []Fact            `json:"facts"`
	Important []Important       `json:"important"`
	// References indexes uses of Go package-level functions and types. It is
	// bounded; ReferencesTruncated reports when later uses were omitted.
	References          []Reference `json:"references,omitempty"`
	ReferencesTruncated bool        `json:"references_truncated,omitempty"`
}

// Changes lists what differs between two maps of one folder.
type Changes struct {
	Added    []string `json:"added,omitempty"`
	Modified []string `json:"modified,omitempty"`
	Removed  []string `json:"removed,omitempty"`
	Renamed  []Rename `json:"renamed,omitempty"`
}

type Rename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (c Changes) Empty() bool {
	return len(c.Added)+len(c.Modified)+len(c.Removed)+len(c.Renamed) == 0
}

func (c Changes) String() string {
	if c.Empty() {
		return "no changes"
	}
	return fmt.Sprintf("%d added, %d modified, %d removed, %d renamed", len(c.Added), len(c.Modified), len(c.Removed), len(c.Renamed))
}

// Build indexes the folder. previous supplies the analysis of unchanged files and
// may be the zero Map, which rebuilds everything.
func Build(ctx context.Context, files Files, directory string, previous Map) (Map, error) {
	rules, err := readRules(files)
	if err != nil {
		return Map{}, err
	}
	sameVersion := previous.Version == version
	if !sameVersion {
		previous.Files = nil
	}
	cache := map[string]Analysis{}
	for p, r := range previous.Files {
		cache[cacheKey(p, r.SHA256)] = r.Analysis
	}
	b := &builder{files: map[string]Record{}, contents: map[string]string{}}
	coverage, _, err := walk(ctx, files, rules, func(file workspace.File) {
		sum := digest(file.Content)
		analysis, ok := cache[cacheKey(file.Path, sum)]
		if !ok {
			analysis = analyze(file.Path, file.Content)
		}
		b.files[file.Path] = Record{SHA256: sum, Size: file.Size, Analysis: analysis}
		b.contents[file.Path] = file.Content
		b.paths = append(b.paths, file.Path)
	})
	if err != nil {
		return Map{}, err
	}
	sort.Strings(b.paths)
	facts, important := b.build()
	references, referencesTruncated := previous.References, previous.ReferencesTruncated
	if !sameVersion || referenceInputsChanged(previous.Files, b.files) {
		references, referencesTruncated = referenceIndex(b.files, b.contents)
	}
	return Map{Version: version, Directory: directory, Extracted: time.Now().UTC().Truncate(time.Second),
		Coverage: coverage, Files: b.files, Facts: facts, Important: important,
		References: references, ReferencesTruncated: referencesTruncated}, nil
}

func cacheKey(path, sum string) string { return path + "\x00" + sum }

func digest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// Diff reports how newer differs from m. A file with the same content under a
// new path counts as renamed.
func (m Map) Diff(newer Map) Changes {
	var c Changes
	gone := map[string][]string{}
	for p, old := range m.Files {
		current, ok := newer.Files[p]
		switch {
		case !ok:
			gone[old.SHA256] = append(gone[old.SHA256], p)
		case current.SHA256 != old.SHA256:
			c.Modified = append(c.Modified, p)
		}
	}
	for _, paths := range gone {
		sort.Strings(paths)
	}
	var added []string
	for p := range newer.Files {
		if _, ok := m.Files[p]; !ok {
			added = append(added, p)
		}
	}
	sort.Strings(added)
	for _, p := range added {
		sum := newer.Files[p].SHA256
		if from := gone[sum]; len(from) > 0 {
			c.Renamed = append(c.Renamed, Rename{from[0], p})
			gone[sum] = from[1:]
			continue
		}
		c.Added = append(c.Added, p)
	}
	for _, paths := range gone {
		c.Removed = append(c.Removed, paths...)
	}
	sort.Strings(c.Modified)
	sort.Strings(c.Removed)
	return c
}

// Stale returns the facts whose sources differ in newer.
func (m Map) Stale(newer Map) []Fact {
	var out []Fact
	for _, fact := range m.Facts {
		for _, source := range fact.Sources {
			if newer.Files[source.Path].SHA256 != source.SHA256 {
				out = append(out, fact)
				break
			}
		}
	}
	return out
}

// Found is one symbol and its file.
type Found struct {
	Path   string `json:"path"`
	Method string `json:"method"`
	Symbol
}

// Find returns declarations whose name contains query, exact matches first.
func (m Map) Find(query string, limit int) []Found {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" || limit <= 0 {
		return nil
	}
	var out []Found
	for p, record := range m.Files {
		for _, symbol := range record.Symbols {
			if strings.Contains(strings.ToLower(symbol.Name), query) {
				out = append(out, Found{p, record.Method, symbol})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		exact := func(f Found) bool { return strings.ToLower(f.Name) == query }
		if exact(out[i]) != exact(out[j]) {
			return exact(out[i])
		}
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out[:min(len(out), limit)]
}

// FindReferences returns uses of Go package-level functions and types whose
// name contains query, exact names first.
func (m Map) FindReferences(query string, limit int) []Reference {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" || limit <= 0 {
		return nil
	}
	var out []Reference
	for _, reference := range m.References {
		if strings.Contains(strings.ToLower(reference.Name), query) {
			out = append(out, reference)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		left, right := out[i], out[j]
		leftExact, rightExact := strings.ToLower(left.Name) == query, strings.ToLower(right.Name) == query
		if leftExact != rightExact {
			return leftExact
		}
		if left.Name != right.Name {
			return left.Name < right.Name
		}
		if left.DeclPath != right.DeclPath {
			return left.DeclPath < right.DeclPath
		}
		if left.DeclLine != right.DeclLine {
			return left.DeclLine < right.DeclLine
		}
		if left.Path != right.Path {
			return left.Path < right.Path
		}
		return left.Line < right.Line
	})
	return out[:min(len(out), limit)]
}

// Markdown renders one dimension, or the whole map when dimension is empty.
func (m Map) Markdown(dimension string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Project map of %s, extracted %s.\n", filepath.Base(m.Directory), m.Extracted.Format(time.RFC3339))
	fmt.Fprintf(&b, "Coverage: %d files in %d directories indexed, %d unsupported, %d excluded.\n",
		m.Coverage.Indexed, m.Coverage.Directories, m.Coverage.Unsupported, m.Coverage.Excluded)
	for _, limit := range m.Coverage.Limits {
		fmt.Fprintf(&b, "Incomplete: %s.\n", limit)
	}
	if dimension == "" && len(m.Important) > 0 {
		b.WriteString("\n## Files to read first\n")
		for _, item := range m.Important {
			fmt.Fprintf(&b, "- %s — %s\n", item.Path, strings.Join(item.Reasons, ", "))
		}
	}
	last := ""
	for _, fact := range m.Facts {
		if dimension != "" && fact.Dimension != dimension {
			continue
		}
		if fact.Dimension != last {
			last = fact.Dimension
			fmt.Fprintf(&b, "\n## %s\n", strings.ToUpper(last[:1])+last[1:])
		}
		fmt.Fprintf(&b, "- [%s] %s", fact.Kind, fact.Text)
		if n := len(fact.Sources); n == 1 && !strings.Contains(fact.Text, fact.Sources[0].Path) {
			fmt.Fprintf(&b, " (%s)", fact.Sources[0].Path)
		}
		b.WriteByte('\n')
	}
	if dimension == "" && len(m.Coverage.Skipped) > 0 {
		b.WriteString("\n## Not learned\n")
		for _, skipped := range m.Coverage.Skipped {
			fmt.Fprintf(&b, "- %s — %s\n", skipped.Path, skipped.Reason)
		}
	}
	return b.String()
}

// Store keeps one map per folder.
type Store struct{ Dir string }

var ErrNotFound = errors.New("this folder has not been mapped")

func (s Store) path(directory string) string {
	// Base makes the path boundary explicit to static analysis. knowledge.ID
	// already returns a restricted filename, never a user-supplied path.
	return filepath.Join(s.Dir, filepath.Base(knowledge.ID(directory))+".json")
}

func (s Store) Load(directory string) (Map, error) {
	data, err := os.ReadFile(s.path(directory))
	if errors.Is(err, fs.ErrNotExist) {
		return Map{}, ErrNotFound
	}
	if err != nil {
		return Map{}, err
	}
	var m Map
	if err := json.Unmarshal(data, &m); err != nil || m.Directory != directory {
		return Map{}, ErrNotFound // damaged caches are rebuilt
	}
	return m, nil
}

func (s Store) Save(m Map) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(s.Dir, ".map-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), s.path(m.Directory))
}

func (s Store) Remove(directory string) error {
	if err := os.Remove(s.path(directory)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Refresh rebuilds the saved map and reports what changed. rebuild ignores cached
// analysis. The first refresh reports no changes.
func (s Store) Refresh(ctx context.Context, files Files, directory string, rebuild bool) (Map, Changes, error) {
	previous, loadErr := s.Load(directory)
	cache := previous
	if rebuild {
		cache = Map{}
	}
	current, err := Build(ctx, files, directory, cache)
	if err != nil {
		return Map{}, Changes{}, err
	}
	var changes Changes
	if loadErr == nil {
		changes = previous.Diff(current)
	}
	return current, changes, s.Save(current)
}

// Status is the freshness of a saved map: "current", "stale" or "unknown".
type Status struct {
	State     string    `json:"state"`
	Extracted time.Time `json:"extracted"`
	Changes   Changes   `json:"changes"`
	Stale     int       `json:"stale_facts"`
}

// Check compares the saved map with the folder without saving anything.
func (s Store) Check(ctx context.Context, files Files, directory string) (Status, Map, error) {
	saved, err := s.Load(directory)
	if err != nil {
		return Status{State: "unknown"}, Map{}, err
	}
	current, err := Build(ctx, files, directory, saved)
	if err != nil {
		return Status{State: "unknown", Extracted: saved.Extracted}, saved, err
	}
	status := Status{State: "current", Extracted: saved.Extracted, Changes: saved.Diff(current), Stale: len(saved.Stale(current))}
	if !status.Changes.Empty() {
		status.State = "stale"
	}
	return status, saved, nil
}
