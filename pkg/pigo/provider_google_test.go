package pigo

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGoogleSimpleTextStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "placeholder-api-key" {
			t.Errorf("expected api key header, got %q", r.Header.Get("x-goog-api-key"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("expected flusher")
		}

		chunks := []string{
			`{"responseId":"r1","candidates":[{"content":{"parts":[{"text":"Hello "}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"text":"world"}]}}]}`,
			`{"candidates":[{"content":{"parts":[]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":2,"totalTokenCount":12}}`,
		}
		for _, chunk := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			flusher.Flush()
		}
	}))
	defer server.Close()

	model := Model{
		ID:            "gemini-2.0-flash",
		API:           "google-generative-ai",
		Provider:      "google",
		BaseURL:       server.URL,
		Input:         []InputType{InputText, InputImage},
		ContextWindow: 1048576,
		MaxTokens:     8192,
	}

	stream := streamGoogle(model, Context{
		Messages: []Message{UserMessage{Content: "hi"}},
	}, ProviderStreamOptions{APIKey: "placeholder-api-key"})

	events := collectAssistantMessageEvents(stream.Events())
	result := stream.Result()

	if result.StopReason != StopReasonStop {
		t.Errorf("expected stop reason stop, got %q", result.StopReason)
	}
	if result.Usage.Input != 10 || result.Usage.Output != 2 {
		t.Errorf("expected input 10 output 2, got %d %d", result.Usage.Input, result.Usage.Output)
	}
	if len(result.Content) != 1 {
		t.Fatalf("expected 1 content block, got %d", len(result.Content))
	}
	text, ok := result.Content[0].(TextContent)
	if !ok || text.Text != "Hello world" {
		t.Errorf("expected text 'Hello world', got %+v", result.Content[0])
	}

	if !hasEventType(events, AssistantMessageEventTextStart) {
		t.Error("expected text_start event")
	}
	if !hasEventType(events, AssistantMessageEventTextEnd) {
		t.Error("expected text_end event")
	}
	if !hasEventType(events, AssistantMessageEventDone) {
		t.Error("expected done event")
	}
}

func TestGoogleThinkingStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		chunks := []string{
			`{"candidates":[{"content":{"parts":[{"thought":true,"text":"Let me think"}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"thought":true,"text":"..."}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"text":"Done"}]}}]}`,
			`{"candidates":[{"content":{"parts":[]},"finishReason":"STOP"}]}`,
		}
		for _, chunk := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			flusher.Flush()
		}
	}))
	defer server.Close()

	model := Model{
		ID:            "gemini-2.5-flash",
		API:           "google-generative-ai",
		Provider:      "google",
		BaseURL:       server.URL,
		Reasoning:     true,
		Input:         []InputType{InputText},
		ContextWindow: 1048576,
		MaxTokens:     65536,
	}

	stream := streamGoogle(model, Context{
		Messages: []Message{UserMessage{Content: "solve"}},
	}, ProviderStreamOptions{APIKey: "placeholder-api-key", Reasoning: ThinkingLevelHigh})

	result := stream.Result()
	if len(result.Content) != 2 {
		t.Fatalf("expected 2 content blocks, got %d", len(result.Content))
	}
	thinking, ok := result.Content[0].(ThinkingContent)
	if !ok || thinking.Thinking != "Let me think..." {
		t.Errorf("expected thinking block, got %+v", result.Content[0])
	}
	text, ok := result.Content[1].(TextContent)
	if !ok || text.Text != "Done" {
		t.Errorf("expected text block, got %+v", result.Content[1])
	}
}

func TestGoogleToolCallStream(t *testing.T) {
	const raw = `{"location": "discard-first", "location":"NYC"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		chunks := []string{
			`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"get_weather","args":` + raw + `}},{"functionCall":{"name":"get_weather"}}]}}]}`,
			`{"candidates":[{"content":{"parts":[]},"finishReason":"STOP"}]}`,
		}
		for _, chunk := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			flusher.Flush()
		}
	}))
	defer server.Close()

	model := Model{
		ID:            "gemini-2.0-flash",
		API:           "google-generative-ai",
		Provider:      "google",
		BaseURL:       server.URL,
		Input:         []InputType{InputText},
		ContextWindow: 1048576,
		MaxTokens:     8192,
	}

	stream := streamGoogle(model, Context{
		Messages: []Message{UserMessage{Content: "weather"}},
		Tools: []Tool{{
			Name:        "get_weather",
			Description: "Get weather",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		}},
	}, ProviderStreamOptions{APIKey: "placeholder-api-key"})

	ended := make(map[string]string)
	for event := range stream.Events() {
		if event.Type == AssistantMessageEventToolCallEnd {
			ended[event.ToolCall.ID] = event.ToolCall.RawArguments
		}
	}
	result := stream.Result()
	if result.StopReason != StopReasonToolUse {
		t.Errorf("expected stop reason toolUse, got %q", result.StopReason)
	}
	if len(result.Content) != 2 {
		t.Fatalf("expected 2 content blocks, got %d", len(result.Content))
	}
	call, ok := result.Content[0].(ToolCall)
	if !ok || call.Name != "get_weather" {
		t.Errorf("expected tool call, got %+v", result.Content[0])
	}
	if call.Arguments["location"] != "NYC" {
		t.Errorf("expected location NYC, got %+v", call.Arguments)
	}
	missing := result.Content[1].(ToolCall)
	if len(ended) != 2 || ended[call.ID] != raw || call.RawArguments != raw || ended[missing.ID] != "" || missing.RawArguments != "" || missing.Arguments != nil {
		t.Fatalf("incorrect completed-call evidence: events=%q calls=%+v", ended, result.Content)
	}
	replay, err := json.Marshal(convertGoogleAssistantContent(model, result))
	if err != nil || strings.Contains(string(replay), "discard-first") || !strings.Contains(string(replay), `"args":{"location":"NYC"}`) || !strings.Contains(string(replay), `"args":null`) {
		t.Errorf("unexpected request replay: %s, %v", replay, err)
	}
}

func TestGoogleMissingAPIKey(t *testing.T) {
	model := Model{
		ID:            "gemini-2.0-flash",
		API:           "google-generative-ai",
		Provider:      "google",
		BaseURL:       "http://localhost",
		Input:         []InputType{InputText},
		ContextWindow: 1048576,
		MaxTokens:     8192,
	}

	stream := streamGoogle(model, Context{
		Messages: []Message{UserMessage{Content: "hi"}},
	}, ProviderStreamOptions{})

	result := stream.Result()
	if result.StopReason != StopReasonError {
		t.Errorf("expected error stop reason, got %q", result.StopReason)
	}
	if !strings.Contains(result.ErrorMessage, "missing api key") {
		t.Errorf("expected missing api key error, got %q", result.ErrorMessage)
	}
}

func TestGoogleErrorResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Invalid API key"}}`))
	}))
	defer server.Close()

	model := Model{
		ID:            "gemini-2.0-flash",
		API:           "google-generative-ai",
		Provider:      "google",
		BaseURL:       server.URL,
		Input:         []InputType{InputText},
		ContextWindow: 1048576,
		MaxTokens:     8192,
	}

	stream := streamGoogle(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{APIKey: "bad"})
	result := stream.Result()
	if result.StopReason != StopReasonError {
		t.Errorf("expected error stop reason, got %q", result.StopReason)
	}
	if !strings.Contains(result.ErrorMessage, "Invalid API key") {
		t.Errorf("expected invalid api key error, got %q", result.ErrorMessage)
	}
}

func TestGoogleImageDowngradeNonVisionModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodyStr := string(body)
		if strings.Contains(bodyStr, "inlineData") {
			t.Error("non-vision model should not send inline image data")
		}
		if !strings.Contains(bodyStr, "image omitted") {
			t.Error("expected image placeholder in request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}\n\n")
	}))
	defer server.Close()

	model := Model{
		ID:            "gemini-2.0-flash-lite",
		API:           "google-generative-ai",
		Provider:      "google",
		BaseURL:       server.URL,
		Input:         []InputType{InputText}, // no image support
		ContextWindow: 1048576,
		MaxTokens:     8192,
	}

	stream := streamGoogle(model, Context{
		Messages: []Message{UserMessage{Content: []ContentBlock{
			TextContent{Text: "look"},
			ImageContent{MIMEType: "image/png", Data: "abc123"},
		}}},
	}, ProviderStreamOptions{APIKey: "placeholder-api-key"})

	result := stream.Result()
	if result.StopReason != StopReasonStop {
		t.Errorf("expected stop, got %q", result.StopReason)
	}
}

func collectAssistantMessageEvents(events <-chan AssistantMessageEvent) []AssistantMessageEvent {
	var result []AssistantMessageEvent
	for event := range events {
		result = append(result, event)
	}
	return result
}

func hasEventType(events []AssistantMessageEvent, eventType AssistantMessageEventType) bool {
	for _, event := range events {
		if event.Type == eventType {
			return true
		}
	}
	return false
}

func TestGoogleStreamSimpleViaRegistry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hi\"}]},\"finishReason\":\"STOP\"}]}\n\n")
		flusher.Flush()
	}))
	defer server.Close()

	model := *GetModel("google", "gemini-2.0-flash")
	model.BaseURL = server.URL

	stream := StreamSimple(model, Context{Messages: []Message{UserMessage{Content: "hello"}}}, SimpleStreamOptions{APIKey: "placeholder-api-key"})
	result := stream.Result()
	if result.StopReason != StopReasonStop {
		t.Errorf("expected stop, got %q", result.StopReason)
	}
}

func TestGoogleModelHostedToolCapabilities(t *testing.T) {
	tools := []HostedTool{{Type: HostedToolTypeCodeRunner}, {Type: HostedToolTypeWebSearch}, {Type: HostedToolTypeFetch}}
	for _, id := range []string{"gemma-4-31b-it", "gemma-4-26b-a4b-it", "gemini-decision-1", "gemini-3.8-flash", "gemini-4-hydrogen", "gemini-flash-lite-latest"} {
		t.Run(id, func(t *testing.T) {
			model := *GetModel("google", id)
			snapshot, ok := LookupModelCapabilities("google", id)
			if !ok {
				t.Fatal("model missing")
			}
			wantTools := 3
			if strings.HasPrefix(id, "gemma-") || model.API == "google-decisions" {
				wantTools = 0
			}
			if len(snapshot.HostedTools) != wantTools || len(supportedHostedTools(model, tools)) != wantTools {
				t.Fatalf("snapshot %v and request filtering must both allow %d tools", snapshot.HostedTools, wantTools)
			}
			if model.API == "google-generative-ai" {
				request, err := buildGoogleRequest(model, Context{HostedTools: tools}, ProviderStreamOptions{})
				if err != nil || len(request.Tools) != wantTools {
					t.Fatalf("wire tools = %v, err = %v", request.Tools, err)
				}
			}
			if model.API == "google-interactions" && snapshot.Capabilities.ParallelToolCalls != CapabilityUnsupported {
				t.Fatalf("parallel tool control = %v", snapshot.Capabilities.ParallelToolCalls)
			}
		})
	}
}

func TestGoogleFlashRatesAndCatalogAliases(t *testing.T) {
	cutover := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	if rates := googleFlashRates(cutover.Add(-time.Nanosecond)); rates != (UsageCost{Input: 0.75, Output: 3.75, CacheRead: 0.075}) {
		t.Fatalf("introductory rates = %+v", rates)
	}
	if rates := googleFlashRates(cutover); rates != (UsageCost{Input: 1.5, Output: 7.5, CacheRead: 0.15}) {
		t.Fatalf("standard rates = %+v", rates)
	}
	flash := *GetModel("google", "gemini-flash-latest")
	for _, at := range []time.Time{cutover.Add(-time.Nanosecond), cutover} {
		response := AssistantMessage{Timestamp: at, ResponseModel: "gemini-3.8-flash", Usage: Usage{Input: 1_000_000}}
		if got := googleUsageCost(flash, &response); got.Total != googleFlashRates(at).Input {
			t.Fatalf("request starting %s used wrong rates: %+v", at, got)
		}
	}
	for alias, target := range map[string]string{
		"gemini-flash-latest":      "gemini-3.8-flash",
		"gemini-flash-lite-latest": "gemini-3.5-flash-lite",
		"gemini-pro-latest":        "gemini-3.1-pro-preview",
	} {
		m := GetModel("google", alias)
		for _, usage := range []Usage{{Input: 1, Output: 1}, {Input: 200_001, CacheRead: 3}} {
			want := CalculateCost(*GetModel("google", target), usage)
			if got := CalculateCost(*m, usage); got.Total == 0 || got != want {
				t.Errorf("alias %s cost = %+v, target %s = %+v", alias, got, target, want)
			}
		}
	}
}

func TestGoogleGenerateContentCodeExecutionsAndServedModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		chunks := []string{
			`{"modelVersion":"gemini-3.5-flash-lite","candidates":[{"content":{"parts":[{"executableCode":{"id":"a","language":"PYTHON","code":"print(1)"}},{"executableCode":{"id":"b","language":"PYTHON","code":"print(2)"}}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"codeExecutionResult":{"id":"b","outcome":"OUTCOME_OK","output":"2"}},{"codeExecutionResult":{"id":"a","outcome":"OUTCOME_FAILED","output":"error"}},{"executableCode":{"language":"PYTHON","code":"print(3)"}},{"codeExecutionResult":{"outcome":"OUTCOME_OK","output":"3"}},{"text":"done"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":2,"totalTokenCount":10}}`,
		}
		for _, chunk := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
	}))
	defer server.Close()

	alias := *GetModel("google", "gemini-flash-latest")
	alias.BaseURL = server.URL
	result := Complete(alias, Context{Messages: []Message{UserMessage{Content: "Compute"}}, HostedTools: []HostedTool{{Type: HostedToolTypeCodeRunner}}}, ProviderStreamOptions{APIKey: "fixture"})
	if result.StopReason != StopReasonStop || len(result.HostedToolExecutions) != 3 {
		t.Fatalf("expected three hosted executions, got %+v", result)
	}
	for i, want := range []struct{ id, code, outcome, output string }{
		{"a", "print(1)", "OUTCOME_FAILED", "error"},
		{"b", "print(2)", "OUTCOME_OK", "2"},
		{"", "print(3)", "OUTCOME_OK", "3"},
	} {
		exec := result.HostedToolExecutions[i]
		if exec.Type != HostedToolTypeCodeRunner || exec.ID != want.id || exec.Arguments["code"] != want.code || exec.Result["outcome"] != want.outcome || exec.Result["output"] != want.output {
			t.Fatalf("execution %d = %+v", i, exec)
		}
	}
	served := GetModel("google", "gemini-3.5-flash-lite")
	if result.ResponseModel != served.ID || result.Model != alias.ID || result.Usage.Cost != CalculateCost(*served, result.Usage) {
		t.Fatalf("model identity or billed cost = %+v", result)
	}
	alias.Cost = UsageCost{Input: 7, Output: 21}
	if got := googleUsageCost(alias, &result); got != CalculateCost(alias, result.Usage) {
		t.Fatalf("gateway price override lost: %+v", got)
	}
}
