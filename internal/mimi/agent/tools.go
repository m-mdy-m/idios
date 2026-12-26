package agent

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"idios/internal/mimi/workspace"
)

const readLines = 150

// Files is read-only access to one directory. *workspace.Root implements it;
// callers can wrap it to recheck a permission grant on every access.
type Files interface {
	List(path string) ([]workspace.Entry, error)
	Read(path string) (workspace.File, error)
	Search(ctx context.Context, query string) (workspace.SearchReport, error)
}

// WorkspaceTools exposes one read-only, root-confined directory to the agent.
func WorkspaceTools(root Files) []Tool {
	return []Tool{
		{Name: "list", Description: `list a directory. args: {"path": "."}`, Run: func(_ context.Context, args map[string]string) (string, error) {
			path := args["path"]
			if path == "" {
				path = "."
			}
			entries, err := root.List(path)
			if err != nil {
				return "", err
			}
			var b strings.Builder
			for _, e := range entries {
				if e.Directory {
					fmt.Fprintf(&b, "%s/\n", e.Path)
				} else {
					fmt.Fprintf(&b, "%s (%d bytes)\n", e.Path, e.Size)
				}
			}
			return b.String(), nil
		}},
		{Name: "read", Description: `read a text file. args: {"path": "README.md", "line": 1}`, Run: func(_ context.Context, args map[string]string) (string, error) {
			file, err := root.Read(args["path"])
			if err != nil {
				return "", err
			}
			lines := strings.Split(file.Content, "\n")
			first, _ := strconv.Atoi(args["line"])
			first = max(first, 1)
			if first > len(lines) {
				return "", fmt.Errorf("file has only %d lines", len(lines))
			}
			last := min(first+readLines-1, len(lines))
			return fmt.Sprintf("%s lines %d-%d of %d\n%s", file.Path, first, last, len(lines), strings.Join(lines[first-1:last], "\n")), nil
		}},
		{Name: "search", Description: `search file contents. args: {"query": "text"}`, Run: func(ctx context.Context, args map[string]string) (string, error) {
			report, err := root.Search(ctx, args["query"])
			if err != nil {
				return "", err
			}
			if len(report.Results) == 0 {
				return "no matches", nil
			}
			var b strings.Builder
			for _, r := range report.Results {
				fmt.Fprintf(&b, "%s:%d: %s\n", r.Path, r.Line, r.Snippet)
			}
			return b.String(), nil
		}},
	}
}
