package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestOpenRouterWebSearchUsesServerTool(t *testing.T) {
	input := GenerateRequest{Model: "openai/gpt-5.2", WebSearch: true}
	payload, err := openAIProviderPayload(ProviderConfig{Type: ProviderOpenRouter}, input, false)
	if err != nil { t.Fatalf("openAIProviderPayload() error = %v", err) }
	tools, ok := payload["tools"].([]any)
	if !ok || len(tools) != 1 { t.Fatalf("tools = %#v, want one OpenRouter web-search tool", payload["tools"]) }
	tool, ok := tools[0].(map[string]any)
	if !ok || tool["type"] != "openrouter:web_search" { t.Fatalf("tool = %#v, want openrouter:web_search", tools[0]) }
}

func TestWebSearchRejectsUnsupportedProviders(t *testing.T) {
	_, err := openAIProviderPayload(ProviderConfig{Type: ProviderOpenAI}, GenerateRequest{WebSearch: true}, false)
	var providerErr *Error
	if !errors.As(err, &providerErr) || providerErr.Code != "unsupported_capability" { t.Fatalf("error = %v, want unsupported_capability", err) }
}

func TestOpenRouterSearchAnnotationsAreRenderedAsSources(t *testing.T) {
	annotation := openAIAnnotation{Type: "url_citation"}
	annotation.URLCitation.URL = "https://example.com/article"
	annotation.URLCitation.Title = "Example source"
	got := appendOpenRouterSources("A sourced answer.", []openAIAnnotation{annotation, annotation})
	if !strings.Contains(got, "[Example source](https://example.com/article)") { t.Fatalf("sources missing from response: %q", got) }
	if strings.Count(got, "https://example.com/article") != 1 { t.Fatalf("duplicate source was not deduplicated: %q", got) }
}

func TestOllamaPayloadEnablesNativeThinkingOnlyWhenRequested(t *testing.T) {
	base := GenerateRequest{Model: "qwen3:1.7b", Messages: []Message{{Role: "user", Content: "Analyze this passage."}}}
	withoutThinking := ollamaPayload(base, false)
	if _, exists := withoutThinking["think"]; exists {
		t.Fatalf("think option unexpectedly present when neither disabling nor requesting it: %#v", withoutThinking)
	}
	base.ReasoningEffort = "high"
	withThinking := ollamaPayload(base, false)
	if got, ok := withThinking["think"].(bool); !ok || !got {
		t.Fatalf("think option = %#v, want true for advertised native reasoning request", withThinking["think"])
	}
}

func TestOllamaPayloadCanExplicitlyDisableNativeThinking(t *testing.T) {
	base := GenerateRequest{Model: "qwen3:1.7b", Messages: []Message{{Role: "user", Content: "Give a concise answer."}}, DisableThinking: true}
	payload := ollamaPayload(base, false)
	if got, ok := payload["think"].(bool); !ok || got {
		t.Fatalf("think option = %#v, want explicit false when Thinking is Off", payload["think"])
	}
	base.ReasoningEffort = "medium"
	payload = ollamaPayload(base, false)
	if got, ok := payload["think"].(bool); !ok || !got {
		t.Fatalf("think option = %#v, want true when Thinking is enabled", payload["think"])
	}
}

func TestProviderHTTPClientAllowsRuntimeBoundedLongRequests(t *testing.T) {
	client := providerHTTPClient(ProviderConfig{TimeoutSeconds: 120})
	if client.Timeout != 10*time.Minute {
		t.Fatalf("HTTP client timeout = %s, want the Runtime safety ceiling of 10m", client.Timeout)
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("HTTP transport type = %T, want *http.Transport", client.Transport)
	}
	if transport.ResponseHeaderTimeout != 10*time.Minute {
		t.Fatalf("response header timeout = %s, want 10m", transport.ResponseHeaderTimeout)
	}
}

func TestOllamaTranslationPayloadDisablesOnlyAdvertisedThinking(t *testing.T) {
	capable := normalizeReasoningForModel(GenerateRequest{
		Model: "qwen3:1.7b", Task: "translation", ReasoningEffort: "low",
		Messages: []Message{{Role: "user", Content: "Translate this passage."}},
	}, true, true)
	capablePayload := ollamaPayload(capable, false)
	if got, ok := capablePayload["think"].(bool); !ok || got {
		t.Fatalf("capable translation payload think = %#v, want false", capablePayload["think"])
	}

	ordinary := normalizeReasoningForModel(GenerateRequest{
		Model: "qwen2.5:3b", Task: "translation", ReasoningEffort: "low",
		Messages: []Message{{Role: "user", Content: "Translate this passage."}},
	}, false, true)
	ordinaryPayload := ollamaPayload(ordinary, false)
	if _, exists := ordinaryPayload["think"]; exists {
		t.Fatalf("unsupported model translation payload must omit think, got %#v", ordinaryPayload["think"])
	}
}

type ollamaStreamRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip ollamaStreamRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

type ollamaStreamErrorBody struct {
	data    []byte
	err     error
	onError func()
}

func (body *ollamaStreamErrorBody) Read(destination []byte) (int, error) {
	if len(body.data) > 0 {
		n := copy(destination, body.data)
		body.data = body.data[n:]
		return n, nil
	}
	if body.onError != nil {
		body.onError()
		body.onError = nil
	}
	return 0, body.err
}

func (body *ollamaStreamErrorBody) Close() error { return nil }

func newOllamaStreamTestProvider(body io.ReadCloser) *ollamaProvider {
	client := &http.Client{Transport: ollamaStreamRoundTripper(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       body,
			Request:    request,
		}, nil
	})}
	return &ollamaProvider{cfg: ProviderConfig{ID: "ollama-test", BaseURL: "http://127.0.0.1:11434"}, client: client}
}

func requireAIProviderStreamErrorCode(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("Stream() error = nil, want code %q", want)
	}
	var providerErr *Error
	if !errors.As(err, &providerErr) {
		t.Fatalf("Stream() error = %T (%v), want *ai.Error", err, err)
	}
	if providerErr.Code != want {
		t.Fatalf("Stream() error code = %q, want %q (error: %v)", providerErr.Code, want, err)
	}
}

func TestOllamaStreamRequiresTerminalDoneEvent(t *testing.T) {
	t.Run("complete stream emits chunks in order", func(t *testing.T) {
		body := io.NopCloser(strings.NewReader(
			"{\"message\":{\"content\":\"Hello\"}}\n" +
				"{\"message\":{\"content\":\", world\"}}\n" +
				"{\"done\":true}\n",
		))
		provider := newOllamaStreamTestProvider(body)
		var output strings.Builder
		if err := provider.Stream(context.Background(), GenerateRequest{Model: "qwen2.5:3b"}, func(delta string) error {
			output.WriteString(delta)
			return nil
		}); err != nil {
			t.Fatalf("Stream() error = %v, want nil", err)
		}
		if got, want := output.String(), "Hello, world"; got != want {
			t.Fatalf("stream output = %q, want %q", got, want)
		}
	})

	t.Run("clean EOF before done is incomplete", func(t *testing.T) {
		body := io.NopCloser(strings.NewReader("{\"message\":{\"content\":\"partial\"}}\n"))
		provider := newOllamaStreamTestProvider(body)
		var output strings.Builder
		err := provider.Stream(context.Background(), GenerateRequest{Model: "qwen2.5:3b"}, func(delta string) error {
			output.WriteString(delta)
			return nil
		})
		requireAIProviderStreamErrorCode(t, err, "provider_request_failed")
		if got, want := output.String(), "partial"; got != want {
			t.Fatalf("stream preview = %q, want already-emitted partial content %q", got, want)
		}
	})
}

func TestOllamaStreamRejectsMalformedNDJSON(t *testing.T) {
	provider := newOllamaStreamTestProvider(io.NopCloser(strings.NewReader("not-json\n")))
	err := provider.Stream(context.Background(), GenerateRequest{Model: "qwen2.5:3b"}, func(string) error { return nil })
	requireAIProviderStreamErrorCode(t, err, "provider_request_failed")
	if !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("Stream() error = %v, want a malformed-event diagnostic", err)
	}
}

func TestOllamaStreamMapsReadCancellationAndDeadline(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		code string
	}{
		{name: "cancelled", err: context.Canceled, code: "request_cancelled"},
		{name: "deadline", err: context.DeadlineExceeded, code: "request_timed_out"},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := &ollamaStreamErrorBody{
				data: []byte("{\"message\":{\"content\":\"partial\"}}\n"),
				err:  test.err,
			}
			provider := newOllamaStreamTestProvider(body)
			err := provider.Stream(context.Background(), GenerateRequest{Model: "qwen2.5:3b"}, func(string) error { return nil })
			requireAIProviderStreamErrorCode(t, err, test.code)
		})
	}
}

func TestOllamaStreamRejectsProviderErrorEvent(t *testing.T) {
	provider := newOllamaStreamTestProvider(io.NopCloser(strings.NewReader("{\"error\":\"model stopped\"}\n")))
	err := provider.Stream(context.Background(), GenerateRequest{Model: "qwen2.5:3b"}, func(string) error { return nil })
	requireAIProviderStreamErrorCode(t, err, "provider_request_failed")
}

func TestOllamaStreamCancellationTakesPrecedenceOverGenericReadError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	body := &ollamaStreamErrorBody{
		data:    []byte("{\"message\":{\"content\":\"partial\"}}\n"),
		err:     io.ErrUnexpectedEOF,
		onError: cancel,
	}
	provider := newOllamaStreamTestProvider(body)
	err := provider.Stream(ctx, GenerateRequest{Model: "qwen2.5:3b"}, func(string) error { return nil })
	requireAIProviderStreamErrorCode(t, err, "request_cancelled")
}

func TestOllamaStreamEventsNeverExposeHiddenThinking(t *testing.T) {
	body := io.NopCloser(strings.NewReader(
		"{\"message\":{\"thinking\":\"PRIVATE MODEL THINKING MUST NOT LEAK.\",\"content\":\"\"}}\n" +
			"{\"message\":{\"thinking\":\"MORE PRIVATE THINKING.\",\"content\":\"They are not equivalent.\"}}\n" +
			"{\"done\":true}\n",
	))
	provider := newOllamaStreamTestProvider(body)
	var events []ProviderStreamEvent
	err := provider.StreamEvents(context.Background(), GenerateRequest{Model: "qwen3:4b", ReasoningEffort: "medium"}, func(event ProviderStreamEvent) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatalf("StreamEvents() error = %v, want nil", err)
	}
	if len(events) != 1 || events[0].Type != "delta" || events[0].Text != "They are not equivalent." {
		t.Fatalf("events = %#v, want only the final answer delta; Ollama thinking must remain private", events)
	}
	if strings.Contains(fmt.Sprint(events), "PRIVATE MODEL THINKING") || strings.Contains(fmt.Sprint(events), "MORE PRIVATE THINKING") {
		t.Fatalf("raw model thinking leaked through stream events: %#v", events)
	}
}

type openAIStreamRoundTripper func(*http.Request) (*http.Response, error)

func (roundTripper openAIStreamRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTripper(request)
}

func newOpenAIStreamTestProvider(body io.ReadCloser) *openAIProvider {
	client := &http.Client{Transport: openAIStreamRoundTripper(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       body,
			Request:    request,
		}, nil
	})}
	return &openAIProvider{cfg: ProviderConfig{ID: "openai-test", BaseURL: "http://127.0.0.1:1234/v1"}, client: client}
}

func TestOpenAIStreamEventsSeparateReasoningAndRequireDone(t *testing.T) {
	t.Run("only explicit progress summaries are separated from the final answer", func(t *testing.T) {
		body := io.NopCloser(strings.NewReader(
			"data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"PRIVATE RAW CHAIN OF THOUGHT\"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"reasoning_summary\":\"Checking the source evidence.\"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"reasoning_details\":[{\"type\":\"reasoning_summary\",\"summary\":\"One concise progress update.\"},{\"type\":\"reasoning_summary\",\"summary\":\"A follow-up update.\"},{\"type\":\"analysis\",\"summary\":\"PRIVATE UNLABELLED DETAIL\"}]}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"content\":\"The claim is supported.\"}}]}\n\n" +
				"data: [DONE]\n\n",
		))
		provider := newOpenAIStreamTestProvider(body)
		var events []ProviderStreamEvent
		err := provider.StreamEvents(context.Background(), GenerateRequest{Model: "test-model"}, func(event ProviderStreamEvent) error {
			events = append(events, event)
			return nil
		})
		if err != nil {
			t.Fatalf("StreamEvents() error = %v, want nil", err)
		}
		if len(events) != 3 {
			t.Fatalf("got %d events, want two safe summaries and one answer: %#v", len(events), events)
		}
		if events[0].Type != "reasoning_summary" || events[0].Text != "Checking the source evidence." {
			t.Fatalf("first event = %#v, want explicit reasoning_summary", events[0])
		}
		if events[1].Type != "reasoning_summary" || events[1].Text != "One concise progress update. A follow-up update." {
			t.Fatalf("second event = %#v, want typed summary detail", events[1])
		}
		if events[2].Type != "delta" || events[2].Text != "The claim is supported." {
			t.Fatalf("third event = %#v, want answer delta", events[2])
		}
		if strings.Contains(fmt.Sprint(events), "PRIVATE RAW CHAIN OF THOUGHT") || strings.Contains(fmt.Sprint(events), "PRIVATE UNLABELLED DETAIL") {
			t.Fatalf("raw model reasoning leaked through stream events: %#v", events)
		}
	})

	t.Run("truncated stream without done marker is rejected", func(t *testing.T) {
		body := io.NopCloser(strings.NewReader(
			"data: {\"choices\":[{\"delta\":{\"content\":\"Partial answer\"}}]}\n\n",
		))
		provider := newOpenAIStreamTestProvider(body)
		err := provider.StreamEvents(context.Background(), GenerateRequest{Model: "test-model"}, func(ProviderStreamEvent) error {
			return nil
		})
		requireAIProviderStreamErrorCode(t, err, "provider_request_failed")
	})
}
