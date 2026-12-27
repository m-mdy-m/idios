package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"idios/clients/server"
	"idios/internal/mimi/action"
)

// StartMimiServer starts `idios serve` in the background and returns once it
// answers. The idios binary sets it; when nil, mimi only joins a running server.
var StartMimiServer func() error

// mimiServer is the running server that ask and learn are clients of. Without
// one they run in this process, so the CLI keeps working if serve cannot start.
func mimiServer(progress io.Writer) (string, bool) {
	if server.ProbeActive(context.Background()) {
		return server.ActiveURL()
	}
	if StartMimiServer == nil {
		return "", false
	}
	if err := StartMimiServer(); err != nil || !server.ProbeActive(context.Background()) {
		fmt.Fprintln(progress, "· idios serve did not start; running in this process")
		return "", false
	}
	fmt.Fprintln(progress, "· started idios serve")
	return server.ActiveURL()
}

type remoteRequest struct {
	Question     string `json:"question"`
	Root         string `json:"root"`
	ConfirmRead  bool   `json:"confirm_read"`
	ProviderID   string `json:"provider_id,omitempty"`
	Model        string `json:"model,omitempty"`
	AllowCloud   bool   `json:"allow_cloud,omitempty"`
	AllowActions bool   `json:"allow_actions,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	NoSave       bool   `json:"no_save,omitempty"`
	Learn        bool   `json:"learn,omitempty"`
	Rebuild      bool   `json:"rebuild,omitempty"`
}

type remoteEvent struct {
	Type       string `json:"type"`
	Tool       string `json:"tool"`
	Target     string `json:"target"`
	Failed     bool   `json:"failed"`
	Declined   bool   `json:"declined"`
	Text       string `json:"text"`
	Message    string `json:"message"`
	Notes      string `json:"notes"`
	ApprovalID string `json:"approval_id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	SessionID  string `json:"session_id"`
}

// askMimiServer streams one run from the server, asking for approvals on input.
// A nil input declines every approval.
func askMimiServer(ctx context.Context, base string, request remoteRequest, input *bufio.Reader, progress io.Writer) (string, error) {
	response, err := postMimi(ctx, base+"/api/mimi/agent/stream", request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			continue
		}
		var event remoteEvent
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return "", fmt.Errorf("read the server's answer: %w", err)
		}
		switch event.Type {
		case "start":
			if event.Notes != "" {
				fmt.Fprintf(progress, "· saved notes are %s\n", terminalSafe(event.Notes))
			}
			if !request.NoSave {
				fmt.Fprintf(progress, "· session %s\n", terminalSafe(event.SessionID))
			}
		case "tool":
			switch {
			case event.Declined:
				fmt.Fprintln(progress, "  declined")
			case event.Failed:
				fmt.Fprintln(progress, "  failed")
			case event.Text != "":
				fmt.Fprintln(progress, terminalSafe(event.Text))
			}
			fmt.Fprintf(progress, "· %s %s\n", terminalSafe(event.Tool), strconv.Quote(event.Target))
		case "approval":
			approved := false
			if input != nil {
				approved, _ = terminalApprover(input, progress)(ctx, action.Request{Kind: event.Kind, Title: event.Title, Detail: event.Detail})
			} else {
				fmt.Fprintf(progress, "\n%s\ndeclined: approving needs an interactive terminal\n", terminalSafe(event.Title))
			}
			reply, err := postMimi(ctx, base+"/api/mimi/agent/approvals/"+url.PathEscape(event.ApprovalID), map[string]bool{"approve": approved})
			if err != nil {
				return "", err
			}
			_ = reply.Body.Close()
		case "answer":
			return event.Text, nil
		case "error":
			return "", errors.New(event.Message)
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", errors.New("the server closed the connection before answering")
}

func postMimi(ctx context.Context, target string, body any) (*http.Response, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	// No proxy: the server is on this computer. No client timeout: runs are
	// bounded by the server and by ctx.
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		defer response.Body.Close()
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 1<<16)).Decode(&failure)
		if failure.Error == "" {
			failure.Error = response.Status
		}
		return nil, errors.New(failure.Error)
	}
	return response, nil
}
