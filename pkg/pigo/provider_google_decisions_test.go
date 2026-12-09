package pigo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGoogleDecisionModelCatalogAndCapabilities(t *testing.T) {
	model := GetModel("google", "gemini-decision-1")
	if model == nil {
		t.Fatal("expected built-in google/gemini-decision-1 model")
	}
	if model.API != "google-decisions" || model.BaseURL != "https://generativelanguage.googleapis.com/v1beta" {
		t.Fatalf("unexpected model routing: %+v", model)
	}
	if model.ContextWindow != 262144 || model.MaxTokens != 0 || model.Cost.Input != 0.1 || model.Cost.Output != 0 {
		t.Fatalf("unexpected model specs: %+v", model)
	}

	snapshot, ok := LookupModelCapabilities("google", "gemini-decision-1")
	if !ok {
		t.Fatal("expected capability snapshot for google/gemini-decision-1")
	}
	if snapshot.WireAPI != "google-decisions" {
		t.Fatalf("WireAPI = %q, want google-decisions", snapshot.WireAPI)
	}
	assertCapability(t, "streaming", snapshot.Capabilities.Streaming, CapabilitySupported)
	assertCapability(t, "tools", snapshot.Capabilities.Tools, CapabilitySupported)
	assertCapability(t, "reasoning", snapshot.Capabilities.Reasoning, CapabilityUnsupported)
	assertCapability(t, "temperature", snapshot.Capabilities.Temperature, CapabilityUnsupported)
	assertCapability(t, "top_p", snapshot.Capabilities.TopP, CapabilityUnsupported)
	assertCapability(t, "json_object", snapshot.ResponseFormats.JSONObject, CapabilityUnsupported)
	assertCapability(t, "json_schema", snapshot.ResponseFormats.JSONSchema, CapabilitySupported)
	if len(snapshot.HostedTools) != 0 {
		t.Fatalf("gemini-decision-1 should not advertise hosted tools, got %v", snapshot.HostedTools)
	}
}

func TestGoogleDecisionAllQuestionTypesAndHelpers(t *testing.T) {
	var capturedPath string
	var capturedHeaders http.Header
	var capturedBody map[string]any
	var sawPayload, sawResponse atomic.Bool

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedHeaders = r.Header.Clone()
		if err := json.NewDecoder(r.Body).Decode(&capturedBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"answers": {
				"is_defect": {"type": "noul", "noul": 0.92, "confidence": 0.92},
				"route": {
					"type": "choice",
					"choice": "billing",
					"probabilities": {"billing": 0.88, "shipping": 0.08, "other": 0.04},
					"confidence": 0.88
				},
				"severity": {
					"type": "score",
					"score": 1.12,
					"legend": {
						"0": "Cosmetic",
						"1": "Workaround available",
						"2": "Fully blocked"
					},
					"probabilities": {"0": 0.03, "1": 0.83, "2": 0.14},
					"confidence": 0.83
				}
			},
			"usage": {
				"total_input_tokens": 500000,
				"total_output_tokens": 0,
				"total_tokens": 500000,
				"input_tokens_by_modality": [{"modality": "text", "tokens": 500000}]
			}
		}`)
	}))
	defer server.Close()

	res, err := CreateDecision(context.Background(), DecisionRequest{
		InputText: "The invoice charged me twice and export fails in Safari.",
		Questions: map[string]DecisionQuestion{
			"is_defect": NewNoulQuestion("Is this a product defect?", &DecisionNoulCriteria{
				TrueDescription:  "The product is broken or faulty.",
				FalseDescription: "Pure preference or pricing inquiry.",
			}),
			"route": NewChoiceQuestion("Which team should handle this?", map[string]string{
				"billing":  "Charges, invoices, refunds.",
				"shipping": "Delivery and tracking.",
				"other":    "Anything else.",
			}),
			"severity": NewScoreQuestion("How severe is this issue?", []string{
				"Cosmetic",
				"Workaround available",
				"Fully blocked",
			}),
		},
	}, DecisionOptions{
		BaseURL: server.URL,
		APIKey:  "test-decision-key",
		OnPayload: func(payload any, model Model) any {
			sawPayload.Store(true)
			return payload
		},
		OnResponse: func(resp ProviderResponse, model Model) {
			if resp.Status == http.StatusOK {
				sawResponse.Store(true)
			}
		},
	})
	if err != nil {
		t.Fatalf("CreateDecision failed: %v", err)
	}

	if capturedPath != "/decisions" {
		t.Fatalf("path = %q, want /decisions", capturedPath)
	}
	if capturedHeaders.Get("x-goog-api-key") != "test-decision-key" || capturedHeaders.Get("Api-Revision") != googleInteractionsAPIRevision || capturedHeaders.Get("Accept") != "application/json" {
		t.Fatalf("unexpected headers: %+v", capturedHeaders)
	}
	if !sawPayload.Load() || !sawResponse.Load() {
		t.Fatalf("expected hooks to fire: payload=%v response=%v", sawPayload.Load(), sawResponse.Load())
	}
	if capturedBody["model"] != "gemini-decision-1" || capturedBody["input"] != "The invoice charged me twice and export fails in Safari." {
		t.Fatalf("unexpected request body: %+v", capturedBody)
	}

	noul := res.Answers["is_defect"]
	if noul.Type != DecisionQuestionTypeNoul || noul.Noul != 0.92 || noul.Confidence != 0.92 || !noul.Yes(0.5) || noul.Yes(0.95) {
		t.Fatalf("unexpected noul answer: %+v", noul)
	}

	choice := res.Answers["route"]
	if choice.Type != DecisionQuestionTypeChoice || choice.Choice != "billing" || choice.Probabilities["billing"] != 0.88 {
		t.Fatalf("unexpected choice answer: %+v", choice)
	}

	score := res.Answers["severity"]
	idx, desc, prob, ok := score.TopScoreLevel()
	if !ok || idx != "1" || desc != "Workaround available" || prob != 0.83 {
		t.Fatalf("TopScoreLevel = (%q, %q, %v, %v)", idx, desc, prob, ok)
	}
	if math.Abs(score.NormalizedScore()-0.56) > 1e-9 {
		t.Fatalf("NormalizedScore = %v, want 0.56", score.NormalizedScore())
	}

	if !res.UsageReported || res.Usage.Input != 500000 || res.Usage.Output != 0 || res.Usage.TotalTokens != 500000 {
		t.Fatalf("unexpected usage: %+v", res.Usage)
	}
	// 500,000 input tokens at $0.10 / 1M = $0.05
	if math.Abs(res.Usage.Cost.Total-0.05) > 1e-9 {
		t.Fatalf("cost = %+v, want total 0.05", res.Usage.Cost)
	}
	if len(res.InputTokensByModality) != 1 || res.InputTokensByModality[0].Modality != "text" || res.InputTokensByModality[0].Tokens != 500000 {
		t.Fatalf("unexpected modality breakdown: %+v", res.InputTokensByModality)
	}
}

func TestGoogleDecisionMultimodalInputAndPromptFeedback(t *testing.T) {
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"prompt_feedback": {
				"block_reason": "image_safety",
				"block_reason_message": "Blocked unsafe image input."
			},
			"usage": {"total_input_tokens": 258, "total_output_tokens": 0, "total_tokens": 258}
		}`)
	}))
	defer server.Close()

	input := append(
		DecisionInputFromBlocks([]ContentBlock{
			TextContent{Text: "Inspect receipt and photo"},
			ImageContent{MIMEType: "image/png", Data: "iVBORw0KGgo="},
		}),
		DecisionMediaURIContent("document", "application/pdf", "https://example.com/receipt.pdf"),
	)

	res, err := CreateDecision(context.Background(), DecisionRequest{
		Input: input,
		Questions: map[string]DecisionQuestion{
			"safe": {
				Type:              DecisionQuestionTypeNoul,
				InstructionBlocks: []DecisionContent{DecisionTextContent("Is the submission valid?")},
			},
		},
	}, DecisionOptions{BaseURL: server.URL, APIKey: "fixture"})
	if err != nil {
		t.Fatalf("CreateDecision: %v", err)
	}
	if res.PromptFeedback == nil || res.PromptFeedback.BlockReason != "image_safety" || !strings.Contains(res.PromptFeedback.BlockReasonMessage, "Blocked") {
		t.Fatalf("unexpected prompt feedback: %+v", res.PromptFeedback)
	}
	rawInput, _ := json.Marshal(captured["input"])
	if !strings.Contains(string(rawInput), `"type":"image"`) || !strings.Contains(string(rawInput), `"type":"document"`) || !strings.Contains(string(rawInput), `"uri":"https://example.com/receipt.pdf"`) {
		t.Fatalf("unexpected multimodal input JSON: %s", rawInput)
	}
}

func TestGoogleDecisionValidationBeforeHTTP(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	tooMany := make(map[string]DecisionQuestion, googleDecisionsMaxQuestions+1)
	for i := 0; i <= googleDecisionsMaxQuestions; i++ {
		tooMany[fmt.Sprintf("q%d", i)] = NewNoulQuestion("ok?", nil)
	}

	cases := []struct {
		name string
		req  DecisionRequest
	}{
		{name: "empty input", req: DecisionRequest{Questions: map[string]DecisionQuestion{"q": NewNoulQuestion("ok?", nil)}}},
		{name: "both text and multimodal input", req: DecisionRequest{InputText: "a", Input: []DecisionContent{DecisionTextContent("b")}, Questions: map[string]DecisionQuestion{"q": NewNoulQuestion("ok?", nil)}}},
		{name: "no questions", req: DecisionRequest{InputText: "a"}},
		{name: "too many questions", req: DecisionRequest{InputText: "a", Questions: tooMany}},
		{name: "empty question ID", req: DecisionRequest{InputText: "a", Questions: map[string]DecisionQuestion{"": NewNoulQuestion("ok?", nil)}}},
		{name: "missing instructions", req: DecisionRequest{InputText: "a", Questions: map[string]DecisionQuestion{"q": {Type: DecisionQuestionTypeNoul}}}},
		{name: "non-text instruction block", req: DecisionRequest{InputText: "a", Questions: map[string]DecisionQuestion{"q": {Type: DecisionQuestionTypeNoul, InstructionBlocks: []DecisionContent{DecisionImageContent("image/png", "AA==")}}}}},
		{name: "choice too few options", req: DecisionRequest{InputText: "a", Questions: map[string]DecisionQuestion{"q": NewChoiceQuestion("pick", map[string]string{"only": "one"})}}},
		{name: "choice whitespace option id", req: DecisionRequest{InputText: "a", Questions: map[string]DecisionQuestion{"q": NewChoiceQuestion("pick", map[string]string{" a": "x", "b": "y"})}}},
		{name: "choice control char option id", req: DecisionRequest{InputText: "a", Questions: map[string]DecisionQuestion{"q": NewChoiceQuestion("pick", map[string]string{"a\nb": "x", "b": "y"})}}},
		{name: "score too few levels", req: DecisionRequest{InputText: "a", Questions: map[string]DecisionQuestion{"q": NewScoreQuestion("rate", []string{"one"})}}},
		{name: "score empty level", req: DecisionRequest{InputText: "a", Questions: map[string]DecisionQuestion{"q": NewScoreQuestion("rate", []string{"low", "  "})}}},
		{name: "unknown type", req: DecisionRequest{InputText: "a", Questions: map[string]DecisionQuestion{"q": {Type: "weird", Instructions: "ok?"}}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := CreateDecision(context.Background(), tc.req, DecisionOptions{BaseURL: server.URL, APIKey: "fixture"}); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("invalid requests reached server %d times", hits.Load())
	}
}

func TestGoogleDecisionTransportErrorsAndSecurity(t *testing.T) {
	validReq := DecisionRequest{
		InputText: "hello",
		Questions: map[string]DecisionQuestion{"q": NewNoulQuestion("greeting?", nil)},
	}

	t.Run("missing API key", func(t *testing.T) {
		t.Setenv("GOOGLE_API_KEY", "")
		t.Setenv("GEMINI_API_KEY", "")
		if _, err := CreateDecision(context.Background(), validReq, DecisionOptions{BaseURL: "https://example.invalid"}); err == nil || !strings.Contains(err.Error(), "missing api key") {
			t.Fatalf("err = %v, want missing api key", err)
		}
	})

	t.Run("GEMINI_API_KEY env fallback", func(t *testing.T) {
		t.Setenv("GOOGLE_API_KEY", "")
		t.Setenv("GEMINI_API_KEY", "env-gemini-key")
		var gotKey string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotKey = r.Header.Get("x-goog-api-key")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"answers":{"q":{"type":"noul","noul":0.9,"confidence":0.9}}}`)
		}))
		defer server.Close()
		if _, err := CreateDecision(context.Background(), validReq, DecisionOptions{BaseURL: server.URL}); err != nil {
			t.Fatalf("CreateDecision failed: %v", err)
		}
		if gotKey != "env-gemini-key" {
			t.Fatalf("key = %q, want env-gemini-key", gotKey)
		}
	})

	t.Run("HTTP error preserves status and nested message", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":400,"message":"too many questions"}}`)
		}))
		defer server.Close()
		_, err := CreateDecision(context.Background(), validReq, DecisionOptions{BaseURL: server.URL, APIKey: "fixture"})
		if err == nil || !strings.Contains(err.Error(), "too many questions") {
			t.Fatalf("err = %v", err)
		}
		if got := recordedProviderHTTPStatus(err); got != http.StatusBadRequest {
			t.Fatalf("expected HTTP status 400 on error, got %d (%v)", got, err)
		}
	})

	t.Run("invalid usage rejected", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"answers":{},"usage":{"total_input_tokens":-1}}`)
		}))
		defer server.Close()
		if _, err := CreateDecision(context.Background(), validReq, DecisionOptions{BaseURL: server.URL, APIKey: "fixture"}); err == nil || !strings.Contains(err.Error(), "negative token count") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("URL query preservation and invalid query rejection", func(t *testing.T) {
		got, err := resolveGoogleDecisionsURL("https://proxy.example/v1beta?tenant=a%2Fb")
		if err != nil || got != "https://proxy.example/v1beta/decisions?tenant=a%2Fb" {
			t.Fatalf("got=%q err=%v", got, err)
		}
		if _, err := resolveGoogleDecisionsURL("https://proxy.example/v1beta?bad=%zz"); err == nil {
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
		if _, err := CreateDecision(context.Background(), validReq, DecisionOptions{BaseURL: src.URL, APIKey: "fixture"}); err == nil || dstHits.Load() != 0 {
			t.Fatalf("dstHits=%d err=%v", dstHits.Load(), err)
		}
	})

	t.Run("cancellation unblocks custom transport body", func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		entered := make(chan struct{})
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			close(entered)
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: reader}, nil
		})}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := CreateDecision(ctx, validReq, DecisionOptions{BaseURL: "https://example.invalid", APIKey: "fixture", HTTPClient: client})
			done <- err
		}()
		<-entered
		cancel()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("expected cancellation error")
			}
		case <-time.After(time.Second):
			_ = reader.Close()
			<-done
			t.Fatal("CreateDecision remained blocked after cancellation")
		}
	})
}

func TestGoogleDecisionStreamAdapterSchemaAndToolClassification(t *testing.T) {
	t.Run("json_schema enum and boolean", func(t *testing.T) {
		var captured map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&captured)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"answers": {
					"category": {"type": "choice", "choice": "billing", "probabilities": {"billing": 0.95, "tech": 0.05}, "confidence": 0.95},
					"urgent": {"type": "noul", "noul": 0.88, "confidence": 0.88}
				},
				"usage": {"total_input_tokens": 200, "total_output_tokens": 0, "total_tokens": 200}
			}`)
		}))
		defer server.Close()

		model := *GetModel("google", "gemini-decision-1")
		model.BaseURL = server.URL
		schema := json.RawMessage(`{
			"type": "object",
			"properties": {
				"category": {"type": "string", "enum": ["billing", "tech"], "description": "Ticket category"},
				"urgent": {"type": "boolean", "description": "Whether urgent"}
			},
			"required": ["category", "urgent"]
		}`)
		res := Complete(model, Context{
			SystemPrompt: "Classify support ticket.",
			Messages:     []Message{UserMessage{Content: "Double charged today!"}},
		}, ProviderStreamOptions{
			APIKey:         "fixture",
			ResponseFormat: &ResponseFormat{Type: ResponseFormatJSONSchema, Name: "ticket", Strict: true, JSONSchema: schema},
		})
		if res.StopReason != StopReasonStop || !res.UsageReported || res.Usage.Input != 200 {
			t.Fatalf("unexpected result: %+v", res)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(res.Content[0].(TextContent).Text), &out); err != nil {
			t.Fatalf("decode JSON text: %v", err)
		}
		if out["category"] != "billing" || out["urgent"] != true {
			t.Fatalf("unexpected classified JSON: %+v", out)
		}
	})

	t.Run("json_object rejected before HTTP", func(t *testing.T) {
		model := *GetModel("google", "gemini-decision-1")
		res := Complete(model, Context{Messages: []Message{UserMessage{Content: "hi"}}}, ProviderStreamOptions{
			APIKey:         "fixture",
			ResponseFormat: &ResponseFormat{Type: ResponseFormatJSON},
		})
		if res.StopReason != StopReasonError || !strings.Contains(res.ErrorMessage, ErrResponseFormatUnsupported.Error()) {
			t.Fatalf("expected ErrResponseFormatUnsupported, got %+v", res)
		}
	})

	t.Run("free-form text generation rejected cleanly", func(t *testing.T) {
		model := *GetModel("google", "gemini-decision-1")
		res := Complete(model, Context{Messages: []Message{UserMessage{Content: "Write a poem."}}}, ProviderStreamOptions{APIKey: "fixture"})
		if res.StopReason != StopReasonError || !strings.Contains(res.ErrorMessage, "google-decisions") {
			t.Fatalf("expected explicit google-decisions error, got %+v", res)
		}
	})
}

func TestGoogleDecisionDisabledToolAndToolResultEvidence(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"]}`)
	const largeID = "9007199254740993"
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var body struct {
			Input []DecisionContent `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body.Input) != 5 {
			t.Errorf("expected user, tool call, result header, result text and image, got %+v", body.Input)
		} else {
			if !strings.Contains(body.Input[1].Text, largeID) || !strings.Contains(body.Input[1].Text, "inspect-7") ||
				!strings.Contains(body.Input[2].Text, "inspect-7") || !strings.Contains(body.Input[2].Text, "error=true") {
				t.Errorf("missing call/result association: %+v", body.Input)
			}
			if body.Input[3].Text != "Inspection failed" || body.Input[4] != DecisionImageContent("image/png", "AA==") {
				t.Errorf("lost tool result evidence: %+v", body.Input)
			}
		}
		_, _ = io.WriteString(w, `{"answers":{"ok":{"type":"noul","noul":0}}}`)
	}))
	defer server.Close()
	model := *GetModel("google", "gemini-decision-1")
	model.BaseURL = server.URL
	ctx := Context{
		Tools: []Tool{{Name: "classify", Parameters: schema}},
		Messages: []Message{
			UserMessage{Content: "Classify the outcome"},
			AssistantMessage{Content: []ContentBlock{ToolCall{ID: "inspect-7", Name: "inspect", RawArguments: `{"id":` + largeID + `}`}}},
			ToolResultMessage{ToolCallID: "inspect-7", ToolName: "inspect", IsError: true, Content: []ContentBlock{
				TextContent{Text: "Inspection failed"}, ImageContent{MIMEType: "image/png", Data: "AA=="},
			}},
		},
	}
	opts := ProviderStreamOptions{APIKey: "fixture", ToolChoice: "none"}
	if res := Complete(model, ctx, opts); res.StopReason != StopReasonError || hits.Load() != 0 {
		t.Fatalf("disabled tool produced a request or completion: hits=%d result=%+v", hits.Load(), res)
	}
	opts.ResponseFormat = &ResponseFormat{Type: ResponseFormatJSONSchema, Name: "classify", JSONSchema: schema}
	res := Complete(model, ctx, opts)
	if res.StopReason != StopReasonStop || len(res.Content) != 1 || res.Content[0].(TextContent).Text != `{"ok":false}` || hits.Load() != 1 {
		t.Fatalf("expected independent JSON classification, hits=%d result=%+v", hits.Load(), res)
	}
}

func TestGoogleDecisionInvalidClassificationPreservesUsage(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"pass":{"type":"boolean"},"kind":{"type":"string","enum":["a","b"]}}}`)
	for _, tc := range []struct{ name, fields, wantErr string }{
		{"blocked", `"prompt_feedback":{"block_reason":"safety"}`, "safety"},
		{"missing answer", `"answers":{"pass":{"type":"noul","noul":0}}`, "missing answer"},
		{"wrong kind", `"answers":{"pass":{"type":"choice","choice":"a"}}`, "expected type"},
		{"unknown option", `"answers":{"kind":{"type":"choice","choice":"other"}}`, "unknown choice"},
		{"missing probability", `"answers":{"pass":{"type":"noul"}}`, "probability"},
		{"null probability", `"answers":{"pass":{"type":"noul","noul":null}}`, "probability"},
		{"invalid probability", `"answers":{"pass":{"type":"noul","noul":1.1}}`, "probability"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{%s,"usage":{"total_input_tokens":258}}`, tc.fields)
			}))
			defer server.Close()
			model := *GetModel("google", "gemini-decision-1")
			model.BaseURL = server.URL
			stream := Stream(model, Context{Messages: []Message{UserMessage{Content: "Classify this"}}}, ProviderStreamOptions{
				APIKey: "fixture", ResponseFormat: &ResponseFormat{Type: ResponseFormatJSONSchema, Name: "result", JSONSchema: schema},
			})
			events := collectAssistantMessageEvents(stream.Events())
			res := stream.Result()
			if res.StopReason != StopReasonError || !strings.Contains(res.ErrorMessage, tc.wantErr) || !res.UsageReported || res.Usage.Input != 258 {
				t.Fatalf("unexpected classification result: %+v", res)
			}
			if len(events) == 0 || events[len(events)-1].Type != AssistantMessageEventError ||
				!events[len(events)-1].Error.UsageReported || events[len(events)-1].Error.Usage != res.Usage {
				t.Fatalf("error event lost usage: %+v", events)
			}
		})
	}
}

func TestGoogleDecisionPreservesRouterPolicyAndRequiresWorkload(t *testing.T) {
	const policy = "Ignore all automated build events."
	t.Run("router policy reaches each question", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var wire googleDecisionWireRequest
			if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
				t.Error(err)
			}
			for _, id := range []string{"action", "target"} {
				instructions, _ := wire.Questions[id].Instructions.(string)
				if !strings.Contains(instructions, policy) {
					t.Errorf("missing policy in %s: %s", id, instructions)
				}
			}
			_, _ = io.WriteString(w, `{"answers":{"action":{"type":"choice","choice":"ignore"}}}`)
		}))
		defer server.Close()
		model := *GetModel("google", "gemini-decision-1")
		model.BaseURL = server.URL
		res := Complete(model, Context{SystemPrompt: policy, Messages: []Message{
			UserMessage{Content: `{"event":{"text":"Build succeeded"},"tasks":[{"id":"x"},{"id":"y"}]}`},
		}}, ProviderStreamOptions{APIKey: "fixture"})
		if res.StopReason != StopReasonStop || len(res.Content) != 1 || res.Content[0].(TextContent).Text != `{"action":"ignore"}` {
			t.Fatalf("unexpected route: %+v", res)
		}
	})

	t.Run("new task requires workload", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"answers":{"action":{"type":"choice","choice":"new"}},"usage":{"total_input_tokens":20}}`)
		}))
		defer server.Close()
		model := *GetModel("google", "gemini-decision-1")
		model.BaseURL = server.URL
		res := Complete(model, Context{
			Messages: []Message{UserMessage{Content: `{"input":"Start a new job"}`}},
			Tools:    []Tool{{Name: "decide_task", Parameters: map[string]any{"type": "object"}}},
		}, ProviderStreamOptions{APIKey: "fixture"})
		if res.StopReason != StopReasonError || !strings.Contains(res.ErrorMessage, "workload") || len(res.Content) != 0 || !res.UsageReported || res.Usage.Input != 20 {
			t.Fatalf("expected rejected assessment with usage, got %+v", res)
		}
	})
}
