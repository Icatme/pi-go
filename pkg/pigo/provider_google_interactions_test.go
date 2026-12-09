package pigo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGoogleCatalogAndCapabilities(t *testing.T) {
	gemini4Models := []struct {
		id           string
		inputCost    float64
		outputCost   float64
		cacheRead    float64
		defaultLevel ModelThinkingLevel
		wantXHigh    bool
		wantLevels   []ModelThinkingLevel
	}{
		{
			id: "gemini-4-hydrogen", inputCost: 1.5, outputCost: 7.5, cacheRead: 0.075,
			defaultLevel: ModelThinkingLevelHigh, wantXHigh: true,
			wantLevels: []ModelThinkingLevel{ModelThinkingLevelLow, ModelThinkingLevelMedium, ModelThinkingLevelHigh, ModelThinkingLevelXHigh},
		},
		{
			id: "gemini-4-neon", inputCost: 3, outputCost: 15, cacheRead: 0.15,
			defaultLevel: ModelThinkingLevelHigh, wantXHigh: true,
			wantLevels: []ModelThinkingLevel{ModelThinkingLevelLow, ModelThinkingLevelMedium, ModelThinkingLevelHigh, ModelThinkingLevelXHigh},
		},
		{
			id: "gemini-4-carbon", inputCost: 4, outputCost: 20, cacheRead: 0.2,
			defaultLevel: ModelThinkingLevelMedium, wantXHigh: false,
			wantLevels: []ModelThinkingLevel{ModelThinkingLevelLow, ModelThinkingLevelMedium, ModelThinkingLevelHigh},
		},
		{
			id: "gemini-4-argon", inputCost: 4, outputCost: 20, cacheRead: 0.2,
			defaultLevel: ModelThinkingLevelMedium, wantXHigh: false,
			wantLevels: []ModelThinkingLevel{ModelThinkingLevelLow, ModelThinkingLevelMedium, ModelThinkingLevelHigh},
		},
	}

	for _, tc := range gemini4Models {
		t.Run(tc.id, func(t *testing.T) {
			model := GetModel("google", tc.id)
			if model == nil {
				t.Fatalf("expected built-in google model %q", tc.id)
			}
			if model.API != "google-interactions" {
				t.Fatalf("API = %q, want google-interactions", model.API)
			}
			if model.BaseURL != "https://generativelanguage.googleapis.com/v1beta" {
				t.Fatalf("BaseURL = %q", model.BaseURL)
			}
			if model.ContextWindow != 1048576 || model.MaxTokens != 65536 {
				t.Fatalf("limits = %d/%d", model.ContextWindow, model.MaxTokens)
			}
			if model.Cost.Input != tc.inputCost || model.Cost.Output != tc.outputCost || model.Cost.CacheRead != tc.cacheRead {
				t.Fatalf("cost = %+v", model.Cost)
			}
			if SupportsXHigh(*model) != tc.wantXHigh {
				t.Fatalf("SupportsXHigh(%q) = %v, want %v", tc.id, SupportsXHigh(*model), tc.wantXHigh)
			}

			snapshot, ok := LookupModelCapabilities("google", tc.id)
			if !ok {
				t.Fatalf("expected capability snapshot for %q", tc.id)
			}
			if snapshot.WireAPI != "google-interactions" {
				t.Fatalf("WireAPI = %q", snapshot.WireAPI)
			}
			if snapshot.Capabilities.DefaultReasoningLevel != tc.defaultLevel {
				t.Fatalf("DefaultReasoningLevel = %q, want %q", snapshot.Capabilities.DefaultReasoningLevel, tc.defaultLevel)
			}
			if !slices.Equal(snapshot.Capabilities.SupportedReasoningLevels, tc.wantLevels) {
				t.Fatalf("SupportedReasoningLevels = %v, want %v", snapshot.Capabilities.SupportedReasoningLevels, tc.wantLevels)
			}
			if snapshot.ResponseFormats.JSONObject != CapabilitySupported || snapshot.ResponseFormats.JSONSchema != CapabilitySupported {
				t.Fatalf("ResponseFormats = %+v", snapshot.ResponseFormats)
			}
			if !slices.Equal(snapshot.HostedTools, []HostedToolType{HostedToolTypeWebSearch, HostedToolTypeFetch, HostedToolTypeCodeRunner}) {
				t.Fatalf("HostedTools = %v", snapshot.HostedTools)
			}
		})
	}

	for _, id := range []string{
		"gemini-3.8-flash",
		"gemini-3.7-flash",
		"gemini-3.6-flash",
		"gemini-3.5-flash",
		"gemini-3.5-flash-lite",
		"gemini-3.1-pro-preview",
		"gemini-3.1-flash-lite",
		"gemini-3-flash-preview",
		"gemini-pro-latest",
		"gemini-flash-latest",
		"gemini-flash-lite-latest",
		"gemma-4-31b-it",
		"gemma-4-26b-a4b-it",
		"gemini-2.5-pro",
		"gemini-2.5-flash",
		"gemini-2.5-flash-lite",
		"gemini-2.0-flash",
		"gemini-2.0-flash-lite",
	} {
		model := GetModel("google", id)
		if model == nil {
			t.Fatalf("expected built-in google model %q", id)
		}
		if model.API != "google-generative-ai" {
			t.Fatalf("model %q API = %q, want google-generative-ai", id, model.API)
		}
	}

	// Verify GoogleInteractionsCompat deep cloning.
	store, streamArgs, midConvo := false, false, true
	orig := Model{
		ID:       "gemini-4-hydrogen",
		Provider: "google",
		API:      "google-interactions",
		Compat: &GoogleInteractionsCompat{
			Store:                          &store,
			StreamFunctionCallArguments:    &streamArgs,
			SupportsMidConvoSystemMessages: &midConvo,
		},
	}
	cloned := cloneModel(orig)
	store, streamArgs, midConvo = true, true, false
	cc := cloned.Compat.(*GoogleInteractionsCompat)
	if *cc.Store != false || *cc.StreamFunctionCallArguments != false || *cc.SupportsMidConvoSystemMessages != true {
		t.Fatalf("GoogleInteractionsCompat pointers aliased across clone: %+v", cc)
	}
}

func TestGoogleInteractionsStreamTextThinkingAndReplay(t *testing.T) {
	var capturedHeaders http.Header
	var capturedPath string
	var capturedBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedHeaders = r.Header.Clone()
		if err := json.NewDecoder(r.Body).Decode(&capturedBody); err != nil {
			t.Errorf("decode request: %v", err)
		}

		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		events := []string{
			`{"event_type":"interaction.created","interaction":{"id":"inter_123","status":"in_progress","model":"gemini-4-hydrogen"}}`,
			`{"event_type":"step.start","index":0,"step":{"type":"thought"}}`,
			`{"event_type":"step.delta","index":0,"delta":{"type":"thought_summary","content":{"type":"text","text":"Analyzing "}}}`,
			`{"event_type":"step.delta","index":0,"delta":{"type":"thought_summary","content":{"type":"text","text":"request."}}}`,
			`{"event_type":"step.delta","index":0,"delta":{"type":"thought_signature","signature":"sig_opaque_42"}}`,
			`{"event_type":"step.stop","index":0}`,
			`{"event_type":"step.start","index":1,"step":{"type":"model_output"}}`,
			`{"event_type":"step.delta","index":1,"delta":{"type":"text","text":"AI learns "}}`,
			`{"event_type":"step.delta","index":1,"delta":{"type":"text","text":"patterns from data."}}`,
			`{"event_type":"step.stop","index":1}`,
			`{"event_type":"interaction.completed","interaction":{"id":"inter_123","status":"completed","usage":{"total_input_tokens":100,"total_cached_tokens":20,"total_output_tokens":15,"total_thought_tokens":35,"total_tokens":150}}}`,
		}
		for _, ev := range events {
			fmt.Fprintf(w, "data: %s\n\n", ev)
			flusher.Flush()
		}
	}))
	defer server.Close()

	model := *GetModel("google", "gemini-4-hydrogen")
	model.BaseURL = server.URL

	stream := StreamSimple(model, Context{
		SystemPrompt: "Be concise.",
		Messages: []Message{
			UserMessage{Content: "Explain how AI works in a few words."},
		},
	}, SimpleStreamOptions{
		APIKey:             "test-gemini-key",
		Reasoning:          ThinkingLevelXHigh,
		MaxTokens:          512,
		PreviousResponseID: "inter_prev",
	})

	events := collectAssistantMessageEvents(stream.Events())
	result := stream.Result()

	if capturedPath != "/interactions" {
		t.Fatalf("path = %q, want /interactions", capturedPath)
	}
	if capturedHeaders.Get("x-goog-api-key") != "test-gemini-key" {
		t.Fatalf("x-goog-api-key = %q", capturedHeaders.Get("x-goog-api-key"))
	}
	if capturedHeaders.Get("Api-Revision") != googleInteractionsAPIRevision {
		t.Fatalf("Api-Revision = %q, want %q", capturedHeaders.Get("Api-Revision"), googleInteractionsAPIRevision)
	}
	if capturedBody["model"] != "gemini-4-hydrogen" || capturedBody["stream"] != true || capturedBody["previous_interaction_id"] != "inter_prev" || capturedBody["system_instruction"] != "Be concise." {
		t.Fatalf("unexpected request body: %+v", capturedBody)
	}
	genCfg := capturedBody["generation_config"].(map[string]any)
	if genCfg["thinking_level"] != "xhigh" || genCfg["thinking_summaries"] != "auto" || genCfg["max_output_tokens"] != float64(512) {
		t.Fatalf("unexpected generation_config: %+v", genCfg)
	}

	if result.StopReason != StopReasonStop {
		t.Fatalf("stop = %q, err = %q", result.StopReason, result.ErrorMessage)
	}
	if result.ResponseID != "inter_123" {
		t.Fatalf("ResponseID = %q, want inter_123", result.ResponseID)
	}
	if len(result.Content) != 2 {
		t.Fatalf("expected 2 content blocks, got %d: %+v", len(result.Content), result.Content)
	}
	thinking := result.Content[0].(ThinkingContent)
	if thinking.Thinking != "Analyzing request." || thinking.ThinkingSignature != "sig_opaque_42" || thinking.SignatureOnly {
		t.Fatalf("unexpected thinking block: %+v", thinking)
	}
	text := result.Content[1].(TextContent)
	if text.Text != "AI learns patterns from data." {
		t.Fatalf("unexpected text block: %+v", text)
	}
	if result.Usage.Input != 80 || result.Usage.CacheRead != 20 || result.Usage.Output != 50 || result.Usage.TotalTokens != 150 || !result.UsageReported {
		t.Fatalf("unexpected usage: %+v", result.Usage)
	}
	if !hasEventType(events, AssistantMessageEventThinkingStart) ||
		!hasEventType(events, AssistantMessageEventThinkingEnd) ||
		!hasEventType(events, AssistantMessageEventTextStart) ||
		!hasEventType(events, AssistantMessageEventTextEnd) ||
		!hasEventType(events, AssistantMessageEventDone) {
		t.Fatalf("missing expected lifecycle events: %+v", events)
	}

	// Verify same-model replay preserves thought step + signature, while foreign model converts thought to model_output.
	sameReplay := convertGoogleInteractionsAssistantSteps(model, result)
	encodedSame, _ := json.Marshal(sameReplay)
	if !strings.Contains(string(encodedSame), `"type":"thought"`) || !strings.Contains(string(encodedSame), `"signature":"sig_opaque_42"`) {
		t.Fatalf("same-model replay lost thought signature: %s", encodedSame)
	}

	otherModel := *GetModel("google", "gemini-4-neon")
	foreignReplay := convertGoogleInteractionsAssistantSteps(otherModel, result)
	encodedForeign, _ := json.Marshal(foreignReplay)
	if strings.Contains(string(encodedForeign), `"type":"thought"`) || strings.Contains(string(encodedForeign), `sig_opaque_42`) {
		t.Fatalf("foreign-model replay leaked thought signature: %s", encodedForeign)
	}
}

func TestGoogleInteractionsToolCallingAndMultimodalResult(t *testing.T) {
	var requests []map[string]any
	var turn atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		requests = append(requests, body)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)

		if turn.Add(1) == 1 {
			events := []string{
				`{"event_type":"interaction.created","interaction":{"id":"inter_turn1","status":"in_progress"}}`,
				`{"event_type":"step.start","index":0,"step":{"type":"function_call","id":"call_weather_1","name":"get_weather"}}`,
				`{"event_type":"step.delta","index":0,"delta":{"type":"arguments_delta","arguments":"{\"city\":\"Tok"}}`,
				`{"event_type":"step.delta","index":0,"delta":{"type":"arguments_delta","arguments":"yo\",\"unit\":\"c\"}"}}`,
				`{"event_type":"step.stop","index":0}`,
				`{"event_type":"interaction.completed","interaction":{"id":"inter_turn1","status":"requires_action"}}`,
			}
			for _, ev := range events {
				fmt.Fprintf(w, "data: %s\n\n", ev)
				flusher.Flush()
			}
			return
		}

		events := []string{
			`{"event_type":"interaction.created","interaction":{"id":"inter_turn2","status":"in_progress"}}`,
			`{"event_type":"step.start","index":0,"step":{"type":"model_output"}}`,
			`{"event_type":"step.delta","index":0,"delta":{"type":"text","text":"Sunny 22C in Tokyo."}}`,
			`{"event_type":"step.stop","index":0}`,
			`{"event_type":"interaction.completed","interaction":{"id":"inter_turn2","status":"completed"}}`,
		}
		for _, ev := range events {
			fmt.Fprintf(w, "data: %s\n\n", ev)
			flusher.Flush()
		}
	}))
	defer server.Close()

	model := *GetModel("google", "gemini-4-hydrogen")
	model.BaseURL = server.URL
	tools := []Tool{{
		Name:        "get_weather",
		Description: "Fetch weather",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}},
	}}

	s1 := Stream(model, Context{
		Messages: []Message{UserMessage{Content: "Weather in Tokyo?"}},
		Tools:    tools,
	}, ProviderStreamOptions{APIKey: "fixture", ToolChoice: "required"})
	ev1 := collectAssistantMessageEvents(s1.Events())
	res1 := s1.Result()

	if res1.StopReason != StopReasonToolUse {
		t.Fatalf("turn 1 stop = %q, err = %q", res1.StopReason, res1.ErrorMessage)
	}
	if len(res1.Content) != 1 {
		t.Fatalf("expected 1 tool call, got %+v", res1.Content)
	}
	call := res1.Content[0].(ToolCall)
	if call.ID != "call_weather_1" || call.Name != "get_weather" || call.Arguments["city"] != "Tokyo" || call.Arguments["unit"] != "c" {
		t.Fatalf("unexpected tool call: %+v", call)
	}
	if call.RawArguments != `{"city":"Tokyo","unit":"c"}` {
		t.Fatalf("RawArguments = %q", call.RawArguments)
	}
	if !hasEventType(ev1, AssistantMessageEventToolCallStart) || !hasEventType(ev1, AssistantMessageEventToolCallDelta) || !hasEventType(ev1, AssistantMessageEventToolCallEnd) {
		t.Fatalf("missing tool call events: %+v", ev1)
	}

	genCfg := requests[0]["generation_config"].(map[string]any)
	if genCfg["tool_choice"] != "any" || genCfg["stream_function_call_arguments"] != true {
		t.Fatalf("unexpected generation_config: %+v", genCfg)
	}

	// Turn 2: return multimodal tool result with error flag and verify function_result encoding.
	res2 := Complete(model, Context{
		Messages: []Message{
			UserMessage{Content: "Weather in Tokyo?"},
			res1,
			ToolResultMessage{
				ToolCallID: call.ID,
				ToolName:   call.Name,
				IsError:    true,
				Content: []ContentBlock{
					TextContent{Text: "radar snapshot"},
					ImageContent{MIMEType: "image/png", Data: "iVBORw0KGgo="},
				},
			},
		},
		Tools: tools,
	}, ProviderStreamOptions{APIKey: "fixture"})

	if res2.StopReason != StopReasonStop || res2.Content[0].(TextContent).Text != "Sunny 22C in Tokyo." {
		t.Fatalf("turn 2 failed: %+v", res2)
	}

	turn2Input := requests[1]["input"].([]any)
	lastStep := turn2Input[len(turn2Input)-1].(map[string]any)
	if lastStep["type"] != "function_result" || lastStep["call_id"] != "call_weather_1" || lastStep["is_error"] != true {
		t.Fatalf("unexpected function_result step: %+v", lastStep)
	}
	subcontent, ok := lastStep["result"].([]any)
	if !ok || len(subcontent) != 2 {
		t.Fatalf("expected multimodal function_result array, got %#v", lastStep["result"])
	}
	imgPart := subcontent[1].(map[string]any)
	if imgPart["type"] != "image" || imgPart["mime_type"] != "image/png" || imgPart["data"] != "iVBORw0KGgo=" {
		t.Fatalf("unexpected image subcontent: %+v", imgPart)
	}
}

func TestGoogleStructuredOutputsBothAPIs(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"answer":{"type":"string"}},"required":["answer"]}`)

	t.Run("google-interactions json_schema", func(t *testing.T) {
		model := *GetModel("google", "gemini-4-hydrogen")
		format := &ResponseFormat{Type: ResponseFormatJSONSchema, Name: "qa_result", Strict: true, JSONSchema: schema}
		if err := ValidateResponseFormat(model, format); err != nil {
			t.Fatalf("ValidateResponseFormat failed: %v", err)
		}
		req, err := buildGoogleInteractionsRequest(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{ResponseFormat: format})
		if err != nil {
			t.Fatalf("buildGoogleInteractionsRequest failed: %v", err)
		}
		if req.ResponseFormat == nil || req.ResponseFormat.Type != "text" || req.ResponseFormat.MIMEType != "application/json" || string(req.ResponseFormat.Schema) != string(schema) {
			t.Fatalf("unexpected interactions response_format: %+v", req.ResponseFormat)
		}
	})

	t.Run("google-interactions json_object", func(t *testing.T) {
		model := *GetModel("google", "gemini-4-neon")
		format := &ResponseFormat{Type: ResponseFormatJSON}
		if err := ValidateResponseFormat(model, format); err != nil {
			t.Fatalf("ValidateResponseFormat failed: %v", err)
		}
		req, err := buildGoogleInteractionsRequest(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{ResponseFormat: format})
		if err != nil {
			t.Fatalf("buildGoogleInteractionsRequest failed: %v", err)
		}
		if req.ResponseFormat == nil || req.ResponseFormat.Type != "text" || req.ResponseFormat.MIMEType != "application/json" || len(req.ResponseFormat.Schema) != 0 {
			t.Fatalf("unexpected interactions json_object response_format: %+v", req.ResponseFormat)
		}
	})

	t.Run("google-generative-ai json_schema", func(t *testing.T) {
		model := *GetModel("google", "gemini-3.8-flash")
		format := &ResponseFormat{Type: ResponseFormatJSONSchema, Name: "qa_result", Strict: true, JSONSchema: schema}
		if err := ValidateResponseFormat(model, format); err != nil {
			t.Fatalf("ValidateResponseFormat failed: %v", err)
		}
		req, err := buildGoogleRequest(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{ResponseFormat: format})
		if err != nil {
			t.Fatalf("buildGoogleRequest failed: %v", err)
		}
		if req.GenerationConfig == nil || req.GenerationConfig.ResponseMIMEType != "application/json" || string(req.GenerationConfig.ResponseJSONSchema) != string(schema) {
			t.Fatalf("unexpected generative-ai generationConfig: %+v", req.GenerationConfig)
		}
	})
}

func TestGoogleHostedToolsBothAPIs(t *testing.T) {
	hosted := []HostedTool{
		{Type: HostedToolTypeWebSearch},
		{Type: HostedToolTypeFetch},
		{Type: HostedToolTypeCodeRunner},
		{Type: HostedToolTypeWebSearch}, // duplicate should be deduplicated
	}

	t.Run("google-interactions request and execution recording", func(t *testing.T) {
		var captured map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&captured)
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			events := []string{
				`{"event_type":"step.start","index":0,"step":{"type":"google_search_call","id":"gs_1","arguments":{"queries":["pi-go"]}}}`,
				`{"event_type":"step.stop","index":0}`,
				`{"event_type":"step.start","index":1,"step":{"type":"google_search_result","call_id":"gs_1","result":[{"title":"pi-go","url":"https://example.com"}]}}`,
				`{"event_type":"step.stop","index":1}`,
				`{"event_type":"step.start","index":2,"step":{"type":"model_output","content":[{"type":"text","text":"Found it."}]}}`,
				`{"event_type":"step.stop","index":2}`,
				`{"event_type":"interaction.completed","interaction":{"id":"inter_gs","status":"completed"}}`,
			}
			for _, ev := range events {
				fmt.Fprintf(w, "data: %s\n\n", ev)
				flusher.Flush()
			}
		}))
		defer server.Close()

		model := *GetModel("google", "gemini-4-hydrogen")
		model.BaseURL = server.URL
		res := Complete(model, Context{
			Messages:    []Message{UserMessage{Content: "search pi-go"}},
			HostedTools: hosted,
		}, ProviderStreamOptions{APIKey: "fixture"})

		if res.StopReason != StopReasonStop || len(res.HostedToolExecutions) != 1 {
			t.Fatalf("unexpected hosted tool result: %+v", res)
		}
		exec := res.HostedToolExecutions[0]
		if exec.ID != "gs_1" || exec.Type != HostedToolTypeWebSearch || exec.ProviderToolName != "google_search" || exec.Result == nil {
			t.Fatalf("unexpected hosted tool execution: %+v", exec)
		}
		rawTools, _ := json.Marshal(captured["tools"])
		want := `[{"type":"google_search"},{"type":"url_context"},{"type":"code_execution"}]`
		if string(rawTools) != want {
			t.Fatalf("tools = %s, want %s", rawTools, want)
		}
	})

	t.Run("google-generative-ai hosted tools", func(t *testing.T) {
		model := *GetModel("google", "gemini-3.8-flash")
		req, err := buildGoogleRequest(model, Context{
			Messages:    []Message{UserMessage{Content: "search"}},
			HostedTools: hosted,
		}, ProviderStreamOptions{})
		if err != nil {
			t.Fatalf("buildGoogleRequest: %v", err)
		}
		rawTools, _ := json.Marshal(req.Tools)
		want := `[{"googleSearch":{}},{"urlContext":{}},{"codeExecution":{}}]`
		if string(rawTools) != want {
			t.Fatalf("tools = %s, want %s", rawTools, want)
		}
	})
}

func TestGoogleInteractionsMidConvoSystemInput(t *testing.T) {
	ctx := Context{
		SystemPrompt: "base prompt",
		Tools:        []Tool{{Name: "old_tool", Parameters: map[string]any{"type": "object"}}},
		Messages: []Message{
			UserMessage{Content: "first"},
			SystemMessage{
				Content:      "switch policy",
				ToolsRemoved: []ToolReference{{Name: "old_tool"}},
				ToolsAdded:   []Tool{{Name: "new_tool", Parameters: map[string]any{"type": "object"}}},
			},
			UserMessage{Content: "second"},
		},
	}

	t.Run("native system_input on gemini-4", func(t *testing.T) {
		model := *GetModel("google", "gemini-4-hydrogen")
		req, err := buildGoogleInteractionsRequest(model, ctx, ProviderStreamOptions{})
		if err != nil {
			t.Fatalf("buildGoogleInteractionsRequest: %v", err)
		}
		if req.SystemInstruction != "base prompt" {
			t.Fatalf("SystemInstruction = %q, want base prompt", req.SystemInstruction)
		}
		encoded, _ := json.Marshal(req.Input)
		body := string(encoded)
		if !strings.Contains(body, `"type":"system_input"`) || !strings.Contains(body, `"switch policy"`) || !strings.Contains(body, `"added_tools"`) || !strings.Contains(body, `"removed_tools"`) {
			t.Fatalf("expected native system_input step, got %s", body)
		}
	})

	t.Run("collapsed when compat disabled", func(t *testing.T) {
		model := Model{ID: "gemini-4-hydrogen", Provider: "google", API: "google-interactions", Input: []InputType{InputText}}
		req, err := buildGoogleInteractionsRequest(model, ctx, ProviderStreamOptions{})
		if err != nil {
			t.Fatalf("buildGoogleInteractionsRequest: %v", err)
		}
		if !strings.Contains(req.SystemInstruction, "base prompt") || !strings.Contains(req.SystemInstruction, "switch policy") {
			t.Fatalf("expected collapsed system_instruction, got %q", req.SystemInstruction)
		}
		if len(req.Tools) != 1 || req.Tools[0].Name != "new_tool" {
			t.Fatalf("expected collapsed tools with only new_tool, got %+v", req.Tools)
		}
	})
}

func TestGoogleInteractionsErrorAndEdgeCases(t *testing.T) {
	t.Run("single hop continuation boundary", func(t *testing.T) {
		for _, status := range []string{"requires_continuation", "incomplete", "budget_exceeded"} {
			t.Run(status, func(t *testing.T) {
				var hits atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					hits.Add(1)
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: {\"event_type\":\"step.start\",\"index\":0,\"step\":{\"type\":\"model_output\",\"content\":[{\"type\":\"text\",\"text\":\"partial\"}]}}\n\n")
					fmt.Fprintf(w, "data: {\"event_type\":\"step.stop\",\"index\":0}\n\n")
					fmt.Fprintf(w, "data: {\"event_type\":\"interaction.completed\",\"interaction\":{\"id\":\"inter_cont\",\"status\":%q,\"continuation_token\":\"tok\"}}\n\n", status)
				}))
				defer server.Close()
				model := *GetModel("google", "gemini-4-hydrogen")
				model.BaseURL = server.URL
				res := Complete(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{APIKey: "fixture"})
				if res.StopReason != StopReasonLength || hits.Load() != 1 || res.Content[0].(TextContent).Text != "partial" {
					t.Fatalf("status=%s res=%+v hits=%d", status, res, hits.Load())
				}
			})
		}
	})

	t.Run("HTTP error preserves status and nested message", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":429,"message":"quota exceeded"}}`))
		}))
		defer server.Close()
		model := *GetModel("google", "gemini-4-hydrogen")
		model.BaseURL = server.URL
		res := Complete(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{APIKey: "fixture"})
		status, ok := ProviderHTTPStatusOf(res)
		if res.StopReason != StopReasonError || !ok || status != 429 || !strings.Contains(res.ErrorMessage, "quota exceeded") {
			t.Fatalf("res=%+v status=%d ok=%v", res, status, ok)
		}
	})

	t.Run("SSE error event", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"event_type\":\"error\",\"error\":{\"code\":\"internal\",\"message\":\"backend fault\"}}\n\n")
		}))
		defer server.Close()
		model := *GetModel("google", "gemini-4-hydrogen")
		model.BaseURL = server.URL
		res := Complete(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{APIKey: "fixture"})
		if res.StopReason != StopReasonError || !strings.Contains(res.ErrorMessage, "backend fault") {
			t.Fatalf("res=%+v", res)
		}
	})

	t.Run("invalid usage fails safely", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"event_type\":\"interaction.completed\",\"interaction\":{\"id\":\"i\",\"status\":\"completed\",\"usage\":{\"total_input_tokens\":5,\"total_cached_tokens\":10}}}\n\n")
		}))
		defer server.Close()
		model := *GetModel("google", "gemini-4-hydrogen")
		model.BaseURL = server.URL
		res := Complete(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{APIKey: "fixture"})
		failure, ok := ProviderFailureOf(res)
		if res.StopReason != StopReasonError || !ok || failure.Reason != "invalid_usage" {
			t.Fatalf("res=%+v failure=%+v ok=%v", res, failure, ok)
		}
	})

	t.Run("unary JSON response fallback", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"inter_json","status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":"unary ok"}]}],"usage":{"total_input_tokens":10,"total_output_tokens":5,"total_tokens":15}}`))
		}))
		defer server.Close()
		model := *GetModel("google", "gemini-4-hydrogen")
		model.BaseURL = server.URL
		res := Complete(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{APIKey: "fixture"})
		if res.StopReason != StopReasonStop || res.ResponseID != "inter_json" || res.Content[0].(TextContent).Text != "unary ok" || res.Usage.TotalTokens != 15 {
			t.Fatalf("unexpected unary result: %+v", res)
		}
	})

	t.Run("URL query preservation and invalid query rejection", func(t *testing.T) {
		got, err := resolveGoogleInteractionsURL("https://proxy.example/v1beta?tenant=a%2Fb")
		if err != nil || got != "https://proxy.example/v1beta/interactions?tenant=a%2Fb" {
			t.Fatalf("got=%q err=%v", got, err)
		}
		if _, err := resolveGoogleInteractionsURL("https://proxy.example/v1beta?bad=%zz"); err == nil {
			t.Fatal("expected error for invalid query")
		}
	})

	t.Run("cross-origin redirect blocked", func(t *testing.T) {
		var dstHits atomic.Int32
		dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { dstHits.Add(1) }))
		defer dst.Close()
		src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", dst.URL+"/steal")
			w.WriteHeader(http.StatusTemporaryRedirect)
			_, _ = io.WriteString(w, `{"error":{"message":"redirect"}}`)
		}))
		defer src.Close()
		model := *GetModel("google", "gemini-4-hydrogen")
		model.BaseURL = src.URL
		res := Complete(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{APIKey: "fixture"})
		if dstHits.Load() != 0 || res.StopReason != StopReasonError {
			t.Fatalf("dstHits=%d res=%+v", dstHits.Load(), res)
		}
	})

	t.Run("CR-only SSE framing", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, ": comment\rdata: {\"event_type\":\"step.start\",\"index\":0,\"step\":{\"type\":\"model_output\",\"content\":[{\"type\":\"text\",\"text\":\"cr ok\"}]}}\r\rdata: {\"event_type\":\"interaction.completed\",\"interaction\":{\"id\":\"cr_1\",\"status\":\"completed\"}}\r\r")
		}))
		defer server.Close()
		model := *GetModel("google", "gemini-4-hydrogen")
		model.BaseURL = server.URL
		res := Complete(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{APIKey: "fixture"})
		if res.StopReason != StopReasonStop || res.Content[0].(TextContent).Text != "cr ok" {
			t.Fatalf("res=%+v", res)
		}
	})

	t.Run("cancellation closes custom transport body", func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		entered := make(chan struct{})
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			close(entered)
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: reader}, nil
		})}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		model := *GetModel("google", "gemini-4-hydrogen")
		model.BaseURL = "https://example.invalid"
		s := Stream(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{
			APIKey:         "fixture",
			RequestContext: ctx,
			HTTPClient:     client,
		})
		defer s.Close()
		<-entered
		cancel()
		done := make(chan AssistantMessage, 1)
		go func() { done <- s.Result() }()
		select {
		case res := <-done:
			if res.StopReason != StopReasonAborted {
				t.Fatalf("stop=%q err=%q", res.StopReason, res.ErrorMessage)
			}
		case <-time.After(time.Second):
			_ = reader.Close()
			<-done
			t.Fatal("Result remained blocked after cancellation")
		}
	})
}

func TestGoogleThinkingGemini4XHigh(t *testing.T) {
	// Verify Gemini 4 xhigh works on both google-generative-ai and google-interactions.
	genModel := Model{
		ID:               "gemini-4-hydrogen",
		API:              "google-generative-ai",
		Provider:         "google",
		Reasoning:        true,
		ThinkingLevelMap: gemini4XHighThinkingLevelMap(),
		Input:            []InputType{InputText},
	}
	genReq, err := buildGoogleRequest(genModel, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{Reasoning: ThinkingLevelXHigh})
	if err != nil {
		t.Fatalf("buildGoogleRequest: %v", err)
	}
	wantGen := &googleThinkingConfig{IncludeThoughts: true, ThinkingLevel: "XHIGH"}
	if genReq.GenerationConfig == nil || !reflect.DeepEqual(genReq.GenerationConfig.ThinkingConfig, wantGen) {
		t.Fatalf("generative-ai thinkingConfig = %+v, want %+v", genReq.GenerationConfig, wantGen)
	}

	interModel := *GetModel("google", "gemini-4-hydrogen")
	interReq, err := buildGoogleInteractionsRequest(interModel, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{Reasoning: ThinkingLevelXHigh})
	if err != nil {
		t.Fatalf("buildGoogleInteractionsRequest: %v", err)
	}
	if interReq.GenerationConfig == nil || interReq.GenerationConfig.ThinkingLevel != "xhigh" || interReq.GenerationConfig.ThinkingSummaries != "auto" {
		t.Fatalf("interactions generationConfig = %+v", interReq.GenerationConfig)
	}
}
