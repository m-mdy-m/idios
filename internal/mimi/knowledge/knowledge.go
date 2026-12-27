// Package knowledge keeps what Mimi learned about a directory as readable
// Markdown notes, one per directory, with the sources each note came from.
package knowledge

import (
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
	"unicode/utf8"

	"idios/internal/mimi/workspace"
)

// MaxBodyBytes bounds a note so it always fits in a model request.
const (
	MaxBodyBytes = 16000
	// MaxSources bounds repeated source reads and stale-note checks.
	MaxSources = 200
)

var ErrNotFound = errors.New("no saved knowledge for that directory or ID")

// Source is a file Mimi read, or a directory it listed, with a content hash.
type Source struct {
	Path   string `json:"path"`
	Dir    bool   `json:"dir,omitempty"`
	SHA256 string `json:"sha256"`
}

// Note is what Mimi learned about one directory.
type Note struct {
	ID        string
	Directory string
	Learned   time.Time
	Sources   []Source
	Body      string
}

// FileSource records the content of a file as it was read.
func FileSource(file workspace.File) Source {
	return Source{Path: file.Path, SHA256: hash(file.Content)}
}

// DirSource records the names in a listed directory, so added, removed and
// renamed entries can be noticed later.
func DirSource(path string, entries []workspace.Entry) Source {
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		name := e.Name
		if e.Directory {
			name += "/"
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return Source{Path: filepath.ToSlash(filepath.Clean(path)), Dir: true, SHA256: hash(strings.Join(names, "\x00"))}
}

func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// ID is the stable file name of the note for a canonical directory path.
func ID(directory string) string {
	slug := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		}
		return '-'
	}, filepath.Base(directory))
	slug = strings.Trim(slug, "-")
	if len(slug) > 40 {
		slug = slug[:40]
	}
	if slug == "" {
		slug = "dir"
	}
	return slug + "-" + hash(filepath.Clean(directory))[:8]
}

// Reader is the directory access needed to check sources. *workspace.Root implements it.
type Reader interface {
	List(path string) ([]workspace.Entry, error)
	Read(path string) (workspace.File, error)
}

// Reference renders the note as background for the agent, naming changed sources.
func (n Note) Reference(changed []string) string {
	text := fmt.Sprintf("Notes you saved about this directory on %s:\n%s", n.Learned.Format(time.DateOnly), n.Body)
	if len(changed) == 0 {
		return text
	}
	return text + "\n\nThese sources changed since then, so read them again before relying on the notes: " + Summarize(changed)
}

// Summarize joins a bounded number of changed paths.
func Summarize(paths []string) string {
	const shown = 10
	if len(paths) <= shown {
		return strings.Join(paths, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(paths[:shown], ", "), len(paths)-shown)
}

// Changed lists the sources that no longer match what was learned.
func (n Note) Changed(root Reader) []string {
	var changed []string
	for _, source := range n.Sources {
		current, ok := Source{}, false
		if source.Dir {
			if entries, err := root.List(source.Path); err == nil {
				current, ok = DirSource(source.Path, entries), true
			}
		} else if file, err := root.Read(source.Path); err == nil {
			current, ok = FileSource(file), true
		}
		if !ok || current.SHA256 != source.SHA256 {
			path := source.Path
			if source.Dir {
				path += "/"
			}
			changed = append(changed, path)
		}
	}
	return changed
}

// Store is a folder of notes.
type Store struct{ Dir string }

// Save writes or replaces the note for n.Directory.
func (s Store) Save(n Note) (string, error) {
	if len(n.Sources) > MaxSources {
		n.Sources = n.Sources[:MaxSources]
	}
	n.Body = strings.TrimSpace(n.Body)
	if len(n.Body) > MaxBodyBytes {
		limit := MaxBodyBytes
		for limit > 0 && !utf8.RuneStart(n.Body[limit]) {
			limit--
		}
		n.Body = n.Body[:limit] + "\n[truncated]"
	}
	var b strings.Builder
	line := func(key string, value any) error {
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s: %s\n", key, encoded)
		return nil
	}
	b.WriteString("---\n")
	if err := errors.Join(line("directory", n.Directory), line("learned", n.Learned.UTC().Format(time.RFC3339))); err != nil {
		return "", err
	}
	for _, source := range n.Sources {
		if err := line("source", source); err != nil {
			return "", err
		}
	}
	fmt.Fprintf(&b, "---\n\n%s\n", n.Body)

	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(s.Dir, ".note-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.WriteString(b.String())
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return "", err
	}
	path := s.path(ID(n.Directory))
	return path, os.Rename(temp.Name(), path)
}

func (s Store) path(id string) string { return filepath.Join(s.Dir, id+".md") }

func (s Store) load(id string) (Note, error) {
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return Note{}, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	rest, opened := strings.CutPrefix(text, "---\n")
	header, body, closed := strings.Cut(rest, "\n---\n")
	if !opened || !closed {
		return Note{}, fmt.Errorf("note %s: missing header", id)
	}
	n := Note{ID: id, Body: strings.TrimSpace(body)}
	for _, line := range strings.Split(header, "\n") {
		key, value, _ := strings.Cut(line, ": ")
		var target any
		var source Source
		var learned string
		switch key {
		case "directory":
			target = &n.Directory
		case "learned":
			target = &learned
		case "source":
			target = &source
		default:
			continue
		}
		if err := json.Unmarshal([]byte(value), target); err != nil {
			return Note{}, fmt.Errorf("note %s: %s: %w", id, key, err)
		}
		switch key {
		case "learned":
			if n.Learned, err = time.Parse(time.RFC3339, learned); err != nil {
				return Note{}, fmt.Errorf("note %s: %w", id, err)
			}
		case "source":
			n.Sources = append(n.Sources, source)
		}
	}
	return n, nil
}

// List returns all readable notes ordered by directory. Unreadable notes are
// reported in the error without hiding the others.
func (s Store) List() ([]Note, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var notes []Note
	var failures []error
	for _, entry := range entries {
		id, isNote := strings.CutSuffix(entry.Name(), ".md")
		if !isNote || entry.IsDir() {
			continue
		}
		n, err := s.load(id)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		notes = append(notes, n)
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].Directory < notes[j].Directory })
	return notes, errors.Join(failures...)
}

// Find returns the note with the given ID or directory path. A directory that
// no longer exists still matches by its recorded path.
func (s Store) Find(ref string) (Note, error) {
	notes, listErr := s.List()
	directory, err := filepath.Abs(ref)
	if err != nil {
		return Note{}, err
	}
	raw := directory
	if resolved, err := filepath.EvalSymlinks(directory); err == nil {
		directory = resolved
	}
	for _, n := range notes {
		if n.ID == ref || n.Directory == directory || n.Directory == raw {
			return n, nil
		}
	}
	return Note{}, errors.Join(ErrNotFound, listErr)
}

// Forget deletes the note with the given ID or directory path. A damaged note
// can still be removed by its ID.
func (s Store) Forget(ref string) (string, error) {
	id := ""
	if n, err := s.Find(ref); err == nil {
		id = n.ID
	} else if ref == filepath.Base(ref) && !strings.HasPrefix(ref, ".") {
		id = ref
	} else {
		return "", err
	}
	if err := os.Remove(s.path(id)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", err
	}
	return id, nil
}
