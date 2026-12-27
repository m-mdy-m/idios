package cli

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAskMimiServerApprovesAndReturnsTheAnswer(t *testing.T) {
	var decision string
	decided := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/mimi/agent/stream", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "data: {\"type\":\"approval\",\"approval_id\":\"a1\",\"kind\":\"learn\",\"title\":\"Read and learn /x\"}\n\n")
		w.(http.Flusher).Flush()
		<-decided
		fmt.Fprint(w, "data: {\"type\":\"answer\",\"text\":\"ok\"}\n\n")
	})
	mux.HandleFunc("POST /api/mimi/agent/approvals/a1", func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		decision = string(body)
		close(decided)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	var progress bytes.Buffer
	answer, err := askMimiServer(t.Context(), server.URL, remoteRequest{Question: "q"}, bufio.NewReader(strings.NewReader("y\n")), &progress)
	if err != nil || answer != "ok" || !strings.Contains(decision, `"approve":true`) || !strings.Contains(progress.String(), "Read and learn /x") {
		t.Fatalf("answer %q, %v, decision %q, progress %s", answer, err, decision, progress.String())
	}
}
