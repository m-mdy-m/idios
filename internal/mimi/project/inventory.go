// Package project builds a deterministic, source-grounded map of one folder. No
// model is involved: everything here is read from files or derived from them.
package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"idios/internal/mimi/workspace"
)

// Files is read-only access to one directory. *workspace.Root implements it.
type Files interface {
	List(path string) ([]workspace.Entry, error)
	Read(path string) (workspace.File, error)
}

// RulesFile is an optional file at the folder root that narrows or widens what is
// indexed. It can never expose what the workspace itself refuses.
const RulesFile = "mimi.json"

// Rules bound an inventory. Patterns use *, ? and ** and match relative paths; a
// pattern without a slash matches a file or directory name at any depth.
type Rules struct {
	Include  []string `json:"include,omitempty"`
	Exclude  []string `json:"exclude,omitempty"`
	MaxFiles int      `json:"max_files,omitempty"`
}

const (
	DefaultMaxFiles = 3000
	hardMaxFiles    = 10000
	maxDirectories  = 1000
	maxDepth        = 16
	maxTotalBytes   = 64 << 20
	maxReported     = 100
)

// defaultExcludes are build outputs. An include pattern brings them back.
var defaultExcludes = []string{"dist", "build", "target", "bin", "coverage", "__pycache__", "*.min.js", "*.min.css", "*.map"}

// Skipped is something seen but not indexed, and why.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Coverage states what the map does and does not include.
type Coverage struct {
	Indexed     int       `json:"indexed"`
	Directories int       `json:"directories"`
	Unsupported int       `json:"unsupported"`
	Excluded    int       `json:"excluded"`
	Skipped     []Skipped `json:"skipped,omitempty"` // the first maxReported
	Limits      []string  `json:"limits,omitempty"`  // limits that cut the inventory short
}

// Complete reports whether every visible file was either indexed or deliberately excluded.
func (c Coverage) Complete() bool { return len(c.Limits) == 0 && c.Unsupported == 0 }

func (c *Coverage) skip(p, reason string) {
	if len(c.Skipped) < maxReported {
		c.Skipped = append(c.Skipped, Skipped{p, reason})
	}
}

func (c *Coverage) limit(text string) {
	for _, l := range c.Limits {
		if l == text {
			return
		}
	}
	c.Limits = append(c.Limits, text)
}

// unsupportedHint explains formats Mimi reports instead of learning.
func unsupportedHint(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		return "PDF text is not extracted here; convert it to .txt or .md"
	case ".doc", ".docx", ".odt", ".ppt", ".pptx", ".xls", ".xlsx":
		return "office documents are not extracted; export to .txt, .md or .csv"
	default:
		return "unsupported or binary format"
	}
}

func matcher(patterns []string) (func(string) bool, error) {
	var full, names []*regexp.Regexp
	for _, pattern := range patterns {
		pattern = strings.Trim(strings.TrimSpace(pattern), "/")
		if pattern == "" {
			continue
		}
		var b strings.Builder
		b.WriteString("^")
		for i := 0; i < len(pattern); i++ {
			switch {
			case strings.HasPrefix(pattern[i:], "**/"):
				b.WriteString("(?:.*/)?")
				i += 2
			case strings.HasPrefix(pattern[i:], "**"):
				b.WriteString(".*")
				i++
			case pattern[i] == '*':
				b.WriteString("[^/]*")
			case pattern[i] == '?':
				b.WriteString("[^/]")
			default:
				b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
			}
		}
		b.WriteString("$")
		re, err := regexp.Compile(b.String())
		if err != nil {
			return nil, fmt.Errorf("pattern %q: %w", pattern, err)
		}
		if strings.Contains(pattern, "/") {
			full = append(full, re)
		} else {
			names = append(names, re)
		}
	}
	return func(p string) bool {
		for _, re := range full {
			if re.MatchString(p) {
				return true
			}
		}
		for _, re := range names {
			if re.MatchString(path.Base(p)) {
				return true
			}
		}
		return false
	}, nil
}

func readRules(files Files) (Rules, error) {
	var rules Rules
	file, err := files.Read(RulesFile)
	if err != nil {
		return rules, nil // optional
	}
	if err := json.Unmarshal([]byte(file.Content), &rules); err != nil {
		return Rules{}, fmt.Errorf("%s is not valid JSON: %w", RulesFile, err)
	}
	return rules, nil
}

// walk visits the folder breadth first in name order and calls visit with every
// readable text file.
func walk(ctx context.Context, files Files, rules Rules, visit func(workspace.File)) (Coverage, []string, error) {
	var coverage Coverage
	excluded, err := matcher(append(append([]string{}, defaultExcludes...), rules.Exclude...))
	if err != nil {
		return coverage, nil, err
	}
	userExcluded, err := matcher(rules.Exclude)
	if err != nil {
		return coverage, nil, err
	}
	included, err := matcher(rules.Include)
	if err != nil {
		return coverage, nil, err
	}
	maxFiles := rules.MaxFiles
	if maxFiles <= 0 {
		maxFiles = DefaultMaxFiles
	}
	maxFiles = min(maxFiles, hardMaxFiles)

	var directories []string
	queue, total := []string{"."}, 0
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return coverage, nil, err
		}
		if coverage.Directories == maxDirectories {
			coverage.limit(fmt.Sprintf("stopped after %d directories", maxDirectories))
			break
		}
		directory := queue[0]
		queue = queue[1:]
		entries, err := files.List(directory)
		if err != nil {
			if directory == "." {
				return coverage, nil, err
			}
			coverage.skip(directory+"/", "directory could not be listed")
			coverage.limit("some directories could not be listed")
			continue
		}
		coverage.Directories++
		directories = append(directories, directory)
		if len(entries) >= workspace.MaxDirectoryEntries {
			coverage.limit(fmt.Sprintf("%s has too many entries; only %d were listed", directory, len(entries)))
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
		for _, entry := range entries {
			// A user exclude always wins; include only overrides the defaults.
			out := userExcluded(entry.Path) || excluded(entry.Path) && !included(entry.Path)
			switch {
			case out:
				coverage.Excluded++
			case entry.Symlink:
				coverage.skip(entry.Path, "symbolic links are not followed")
			case entry.Directory:
				if strings.Count(entry.Path, "/") >= maxDepth {
					coverage.limit(fmt.Sprintf("directories deeper than %d levels were not read", maxDepth))
					continue
				}
				queue = append(queue, entry.Path)
			case !entry.Previewable:
				coverage.Unsupported++
				coverage.skip(entry.Path, unsupportedHint(entry.Name))
			case coverage.Indexed == maxFiles:
				coverage.limit(fmt.Sprintf("stopped after %d files", maxFiles))
			case total+int(entry.Size) > maxTotalBytes:
				coverage.limit(fmt.Sprintf("stopped after %d MiB of text", maxTotalBytes>>20))
			default:
				file, err := files.Read(entry.Path)
				switch {
				case errors.Is(err, workspace.ErrTooLarge):
					coverage.Unsupported++
					coverage.skip(entry.Path, "larger than 1 MiB")
				case errors.Is(err, workspace.ErrNotText):
					coverage.Unsupported++
					reason := "binary content"
					if strings.EqualFold(path.Ext(entry.Name), ".rtf") {
						reason = "RTF could not be extracted"
					}
					coverage.skip(entry.Path, reason)
				case err != nil:
					coverage.skip(entry.Path, "could not be read")
					coverage.limit("some files could not be read")
				default:
					total += len(file.Content)
					coverage.Indexed++
					visit(file)
				}
			}
		}
	}
	return coverage, directories, nil
}
