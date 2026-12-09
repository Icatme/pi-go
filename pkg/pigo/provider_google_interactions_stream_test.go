package pigo

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func googleInteractionFixture(events ...string) *AssistantMessageEventStream {
	var body strings.Builder
	for _, event := range events {
		fmt.Fprintf(&body, "data: %s\n\n", event)
	}
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(body.String())),
		}, nil
	})}
	model := *GetModel("google", "gemini-4-hydrogen")
	return Stream(model, Context{Messages: []Message{UserMessage{Content: "fixture"}}}, ProviderStreamOptions{
		APIKey: "fixture", HTTPClient: client,
	})
}

func TestGoogleInteractionsRequiresTerminalEvent(t *testing.T) {
	const partial = `{"event_type":"step.start","index":0,"step":{"type":"model_output","content":[{"type":"text","text":"half"}]}}`
	for _, trailer := range []string{"", "[DONE]"} {
		stream := googleInteractionFixture(partial, trailer)
		events := collectAssistantMessageEvents(stream.Events())
		result := stream.Result()
		failure, ok := ProviderFailureOf(result)
		if !ok || failure.Reason != "missing_terminal" || result.StopReason != StopReasonError ||
			len(events) == 0 || events[len(events)-1].Type != AssistantMessageEventError {
			t.Fatalf("trailer %q: result=%+v, events=%+v", trailer, result, events)
		}
	}

	// Reading beyond the terminal event would turn this successful response into a parse error.
	stream := googleInteractionFixture(partial, `{"event_type":"interaction.completed","interaction":{"status":"completed"}}`, "invalid")
	if result := stream.Result(); result.StopReason != StopReasonStop || result.ErrorMessage != "" {
		t.Fatalf("completed result = %+v", result)
	}
}

func TestGoogleInteractionsFunctionArgumentDeltas(t *testing.T) {
	const integerArgs = `{"id":9007199254740993}`
	for _, tc := range []struct {
		name, initial, expected string
		fragments               []string
	}{
		{"full arguments at start", integerArgs, integerArgs, nil},
		{"placeholder followed by fragments", "{}", integerArgs, []string{`{"id":9007199`, "254740993}"}},
		{"empty arguments", "{}", "{}", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire := []string{fmt.Sprintf(`{"event_type":"step.start","index":0,"step":{"type":"function_call","id":"call1","name":"lookup","arguments":%s}}`, tc.initial)}
			for _, fragment := range tc.fragments {
				wire = append(wire, fmt.Sprintf(`{"event_type":"step.delta","index":0,"delta":{"type":"arguments_delta","arguments":%q}}`, fragment))
			}
			wire = append(wire, `{"event_type":"step.stop","index":0}`, `{"event_type":"interaction.completed","interaction":{"status":"requires_action"}}`)
			stream := googleInteractionFixture(wire...)
			var deltas strings.Builder
			for event := range stream.Events() {
				if event.Type == AssistantMessageEventToolCallDelta {
					deltas.WriteString(event.Delta)
				}
			}
			result := stream.Result()
			if result.StopReason != StopReasonToolUse || len(result.Content) != 1 {
				t.Fatalf("unexpected result: %+v", result)
			}
			call := result.Content[0].(ToolCall)
			encoded, err := json.Marshal(call.Arguments)
			if err != nil || string(encoded) != tc.expected || call.RawArguments != tc.expected || deltas.String() != tc.expected {
				t.Fatalf("arguments=%s raw=%s deltas=%s err=%v", encoded, call.RawArguments, deltas.String(), err)
			}
		})
	}
}

func TestGoogleInteractionsTruncatedFunctionArguments(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   StopReason
	}{
		{"requires_action", StopReasonError},
		{"incomplete", StopReasonLength},
	} {
		stream := googleInteractionFixture(
			`{"event_type":"step.start","index":0,"step":{"type":"function_call","id":"call1","name":"lookup","arguments":{}}}`,
			`{"event_type":"step.delta","index":0,"delta":{"type":"arguments_delta","arguments":"{"}}`,
			`{"event_type":"step.stop","index":0}`,
			fmt.Sprintf(`{"event_type":"interaction.completed","interaction":{"status":%q}}`, tc.status),
		)
		if result := stream.Result(); result.StopReason != tc.want {
			t.Fatalf("status %s: result = %+v", tc.status, result)
		}
	}
}

func TestGoogleInteractionsHostedToolDeltas(t *testing.T) {
	stream := googleInteractionFixture(
		`{"event_type":"step.start","index":0,"step":{"type":"google_search_call","id":"s"}}`,
		`{"event_type":"step.delta","index":0,"delta":{"type":"google_search_call","arguments":{"queries":["mountain"]}}}`,
		`{"event_type":"step.stop","index":0}`,
		`{"event_type":"step.start","index":1,"step":{"type":"google_search_result","call_id":"s"}}`,
		`{"event_type":"step.delta","index":1,"delta":{"type":"google_search_result","is_error":false}}`,
		`{"event_type":"step.delta","index":1,"delta":{"type":"google_search_result","result":[{"title":"A"}]}}`,
		`{"event_type":"step.delta","index":1,"delta":{"type":"google_search_result","result":[{"title":"B"}]}}`,
		`{"event_type":"step.stop","index":1}`,
		`{"event_type":"interaction.completed","interaction":{"status":"completed"}}`,
	)
	result := stream.Result()
	if result.StopReason != StopReasonStop || len(result.HostedToolExecutions) != 1 {
		t.Fatalf("unexpected hosted tool result: %+v", result)
	}
	exec := result.HostedToolExecutions[0]
	if exec.ID != "s" || exec.Type != HostedToolTypeWebSearch ||
		!reflect.DeepEqual(exec.Arguments["queries"], []any{"mountain"}) ||
		!reflect.DeepEqual(exec.Result, map[string]any{"is_error": false, "value": []any{map[string]any{"title": "A"}, map[string]any{"title": "B"}}}) {
		t.Fatalf("hosted tool execution = %+v", exec)
	}
}

func TestGoogleInteractionsRejectsDisablingParallelToolCalls(t *testing.T) {
	model := *GetModel("google", "gemini-4-hydrogen")
	allowParallel := false
	result := Complete(model, Context{Messages: []Message{UserMessage{Content: "fixture"}}}, ProviderStreamOptions{
		ParallelToolCalls: &allowParallel,
		APIKey:            "fixture",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			t.Error("unsupported option reached transport")
			return nil, fmt.Errorf("unexpected request")
		})},
	})
	if result.StopReason != StopReasonError || !strings.Contains(result.ErrorMessage, "parallel tool calls") {
		t.Fatalf("result = %+v", result)
	}
}
