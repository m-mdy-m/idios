package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"idios/internal/mimi/action"
	"idios/internal/mimi/agent"
	"idios/internal/mimi/knowledge"
	"idios/internal/mimi/learning"
	"idios/internal/mimi/workspace"
)

const (
	kindLearn          = "learn"
	maxMimiSkills      = 32
	maxMimiSkillRunes  = 14000
	maxSkillNameRunes  = 80
	maxSkillAboutRunes = 200
)

type mimiSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

type mimiNotePayload struct {
	ID        string `json:"id"`
	Directory string `json:"directory"`
	Learned   string `json:"learned"`
	Status    string `json:"status"` // current, stale or missing
	Changed   int    `json:"changed"`
	Sources   int    `json:"sources"`
	Body      string `json:"body"`
}

// listMimiNotes shows everything Mimi has learned. Checking whether a note is
// stale hashes its own sources; nothing from them is returned.
func (s *Server) listMimiNotes(w http.ResponseWriter, _ *http.Request) {
	notes, err := learning.Store().List()
	if err != nil && len(notes) == 0 {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read Mimi's notes"})
		return
	}
	out := []mimiNotePayload{}
	for _, note := range notes {
		item := mimiNotePayload{ID: note.ID, Directory: note.Directory, Learned: note.Learned.UTC().Format(time.RFC3339),
			Status: "missing", Sources: len(note.Sources), Body: note.Body}
		if root, err := workspace.Open(note.Directory); err == nil {
			item.Status = "current"
			if changed := note.Changed(root); len(changed) > 0 {
				item.Status, item.Changed = "stale", len(changed)
			}
			_ = root.Close()
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) forgetMimiNote(w http.ResponseWriter, r *http.Request) {
	if _, err := learning.Store().Forget(r.PathValue("id")); err != nil {
		if errors.Is(err, knowledge.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "that note no longer exists"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not delete the note"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// learnTool lets the user ask in chat for a folder to be learned. A folder
// outside the granted one is read only after the user approves it by path.
func learnTool(files grantedFiles, learner learning.Learner, approve action.Approver) agent.Tool {
	return agent.Tool{Name: kindLearn,
		Description: `read a whole folder and save notes about it. Use it only when the user asks you to learn, study or remember a project. args: {"path": "folder path or name, . for this folder"}`,
		Run: func(ctx context.Context, args map[string]string) (string, error) {
			var current string
			if err := files.with(func(root *workspace.Root) error { current = root.Path(); return nil }); err != nil {
				return "", err
			}
			target, err := learning.Resolve(learner.Store, current, args["path"])
			if err != nil {
				return "", err
			}
			root, err := workspace.Open(target)
			if err != nil {
				return "", fmt.Errorf("cannot open %s", target)
			}
			defer root.Close()
			var source agent.Files = root
			if root.Path() == current {
				source = files
			} else {
				approved, err := approve(ctx, action.Request{Kind: kindLearn, Title: "Read and learn " + root.Path(),
					Detail: "Mimi will read text files in\n" + root.Path() + "\nand save a note about them on this computer. Nothing there is changed or run."})
				if err != nil {
					return "", err
				}
				if !approved {
					return "", agent.ErrDeclined
				}
			}
			result, err := learner.Learn(ctx, source, root.Path())
			if err != nil {
				return "", err
			}
			return learnSummary(result), nil
		}}
}

func learnSummary(result learning.Result) string {
	return fmt.Sprintf("Learned %s from %d sources and saved these notes:\n\n%s", result.Note.Directory, len(result.Note.Sources), result.Note.Body)
}

// skillTool offers the skills the user enabled. Only their names are always in
// context; the text is loaded when the model asks for it.
func skillTool(skills []mimiSkill) (agent.Tool, bool) {
	var names []string
	byName := map[string]string{}
	total := 0
	for _, skill := range skills {
		name := strings.Join(strings.Fields(skill.Name), " ")
		content := strings.TrimSpace(skill.Content)
		size := utf8.RuneCountInString(content)
		if name == "" || content == "" || utf8.RuneCountInString(name) > maxSkillNameRunes || total+size > maxMimiSkillRunes || len(names) == maxMimiSkills {
			continue
		}
		total += size
		about := []rune(strings.Join(strings.Fields(skill.Description), " "))
		if len(about) > maxSkillAboutRunes {
			about = about[:maxSkillAboutRunes]
		}
		byName[strings.ToLower(name)] = content
		names = append(names, fmt.Sprintf("%q (%s)", name, string(about)))
	}
	if len(names) == 0 {
		return agent.Tool{}, false
	}
	return agent.Tool{Name: "skill", Instructions: true,
		Description: `load a method the user enabled before a task it fits. args: {"name": "..."}. Available: ` + strings.Join(names, "; "),
		Run: func(_ context.Context, args map[string]string) (string, error) {
			content, ok := byName[strings.ToLower(strings.TrimSpace(args["name"]))]
			if !ok {
				return "", errors.New("no such skill")
			}
			return content, nil
		}}, true
}
