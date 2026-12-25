package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/Icatme/pi-go/internal/jsontext"
	pigo "github.com/Icatme/pi-go/pkg/pigo"
)

var defaultProviderStreamModel StreamModel = pigoStreamModel{}

type pigoStreamModel struct{}

type pigoAssistantStream struct {
	events     chan AssistantEvent
	done       chan struct{}
	requestCtx context.Context
	cancel     context.CancelFunc
	closeOnce  sync.Once
	result     pigoStreamResult
}

type pigoStreamResult struct {
	message Message
	err     error
}

func resolvePigoThinkingLevel(ref ModelRef, requested ThinkingLevel) ThinkingLevel {
	model := pigo.GetModel(pigo.Provider(strings.TrimSpace(ref.Provider)), strings.TrimSpace(ref.Model))
	if model == nil {
		// ResolveModel/Stream reports an unconfigured or unknown model when used.
		return requested
	}
	return ThinkingLevel(pigo.ClampThinkingLevel(*model, pigo.ModelThinkingLevel(requested)))
}

func (pigoStreamModel) Stream(ctx context.Context, request ModelRequest) (AssistantStream, error) {
	provider := strings.TrimSpace(request.Model.Provider)
	modelID := strings.TrimSpace(request.Model.Model)
	if provider == "" || modelID == "" {
		return nil, ErrModelNotConfigured
	}

	model := pigo.GetModel(pigo.Provider(provider), modelID)
	if model == nil {
		return nil, fmt.Errorf("agent: unsupported provider/model %q/%q", provider, modelID)
	}

	resolvedModel := *model
	if request.Model.ProviderConfig.BaseURL != "" {
		resolvedModel.BaseURL = request.Model.ProviderConfig.BaseURL
	}

	requestCtx, cancel := context.WithCancel(ctx)
	stream := pigo.StreamSimple(
		resolvedModel,
		buildPigoContext(request.SystemPrompt, request.Messages, request.Tools),
		buildPigoStreamOptions(requestCtx, request, resolvedModel.Provider),
	)
	return newPigoAssistantStream(requestCtx, cancel, stream), nil
}

func newPigoAssistantStream(requestCtx context.Context, cancel context.CancelFunc, stream *pigo.AssistantMessageEventStream) AssistantStream {
	wrapped := &pigoAssistantStream{
		events:     make(chan AssistantEvent, 1024),
		done:       make(chan struct{}),
		requestCtx: requestCtx,
		cancel:     cancel,
	}

	go func() {
		defer close(wrapped.events)
		defer close(wrapped.done)
		for event := range stream.Events() {
			select {
			case wrapped.events <- convertPigoAssistantEvent(event):
			case <-wrapped.requestCtx.Done():
			}
		}

		final := stream.Result()
		wrapped.result = pigoStreamResult{
			message: convertPigoAssistantMessage(final),
			err:     nil,
		}
	}()

	return wrapped
}

func (s *pigoAssistantStream) Events() <-chan AssistantEvent {
	return s.events
}

func (s *pigoAssistantStream) Wait() (Message, error) {
	<-s.done
	return cloneMessage(s.result.message), s.result.err
}

func (s *pigoAssistantStream) Close() error {
	s.closeOnce.Do(s.cancel)
	return nil
}

func buildPigoContext(systemPrompt string, messages []Message, tools []ToolDefinition) pigo.Context {
	if GetCurrentSystemMessage(messages) != nil {
		messages = cloneMessages(messages)
		changes := toolStateChanges(messages, tools)
		if len(changes.ToolsAdded) > 0 || len(changes.ToolsRemoved) > 0 {
			messages = append(messages, NewSystemMessage(changes))
		}
		return pigo.Context{Messages: convertMessagesToPigo(messages)}
	}
	return pigo.Context{
		SystemPrompt: systemPrompt,
		Messages:     convertMessagesToPigo(messages),
		Tools:        convertToolsToPigo(tools),
	}
}

func convertSystemMessageToPigo(message Message) pigo.SystemMessage {
	payload := cloneSystemPayload(message.System)
	tools := make([]pigo.Tool, len(payload.ToolsAdded))
	for i, tool := range payload.ToolsAdded {
		tools[i] = pigo.Tool{Name: tool.Name, Description: tool.Description, Parameters: tool.Parameters, OutputSchema: tool.OutputSchema, ConstrainedSampling: tool.ConstrainedSampling.Clone()}
	}
	removed := make([]pigo.ToolReference, len(payload.ToolsRemoved))
	for i, tool := range payload.ToolsRemoved {
		removed[i] = pigo.ToolReference{Name: tool.Name}
	}
	return pigo.SystemMessage{Content: payload.Content, Sections: payload.Sections, ToolsAdded: tools, ToolsRemoved: removed, Timestamp: message.Timestamp}
}

func buildPigoStreamOptions(ctx context.Context, request ModelRequest, provider pigo.Provider) pigo.SimpleStreamOptions {
	apiKey := strings.TrimSpace(request.APIKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(request.Model.ProviderConfig.APIKey)
	}
	if apiKey == "" {
		apiKey = pigo.GetEnvAPIKey(provider)
	}

	reasoning := toPigoThinkingLevel(request.ThinkingLevel)
	if provider == "deepseek" && requestedThinkingLevel(request.ThinkingLevel) == ThinkingOff {
		// DeepSeek treats an omitted effort as its default max, so off must be explicit.
		reasoning = pigo.ThinkingLevel(ThinkingOff)
	}
	var onProviderStreamEvent func(json.RawMessage, pigo.Model) error
	if request.OnProviderStreamEvent != nil {
		onProviderStreamEvent = func(data json.RawMessage, model pigo.Model) error {
			ref := cloneModelRef(request.Model)
			ref.Provider = string(model.Provider)
			ref.Model = model.ID
			return request.OnProviderStreamEvent(data, ref)
		}
	}
	return pigo.SimpleStreamOptions{
		APIKey:                apiKey,
		OnProviderStreamEvent: onProviderStreamEvent,
		Auth:                  toPigoAuthConfigs(provider, request.Model.ProviderConfig.Auth),
		Headers:               cloneStringMap(request.Model.ProviderConfig.Headers),
		Transport:             toPigoTransport(request.Transport),
		SessionID:             request.SessionID,
		MaxRetryDelay:         request.MaxRetryDelayMs,
		RequestContext:        ctx,
		Reasoning:             reasoning,
		ThinkingBudgets:       toPigoThinkingBudgets(request.ThinkingBudgets),
	}
}

func convertMessagesToPigo(messages []Message) []pigo.Message {
	if len(messages) == 0 {
		return nil
	}

	converted := make([]pigo.Message, 0, len(messages))
	type failedCallIdentity struct{ id, originalID, name string }
	var failedCalls map[failedCallIdentity]int
	var failedIDs map[string]int
	for _, message := range messages {
		switch message.Role {
		case RoleSystem:
			if message.System != nil {
				converted = append(converted, convertSystemMessageToPigo(message))
			}
		case RoleUser:
			failedCalls = nil
			failedIDs = nil
			if user, ok := convertUserMessageToPigo(message); ok {
				converted = append(converted, user)
			}
		case RoleAssistant:
			failedCalls = nil
			failedIDs = nil
			if message.StopReason == StopReasonError || message.StopReason == StopReasonAborted {
				failedCalls = make(map[failedCallIdentity]int)
				failedIDs = make(map[string]int)
				for _, call := range message.ToolCalls {
					failedCalls[failedCallIdentity{call.ID, call.OriginalID, call.Name}]++
					failedIDs[call.ID]++
				}
			}
			converted = append(converted, convertAssistantMessageToPigo(message))
		case RoleTool:
			// Keep the audit message; only omit an explicitly unexecuted result
			// paired with its failed assistant in this projection's current round.
			result := message.ToolResult
			if result != nil && result.Provenance == ToolResultProvenanceGenerationFailedUnexecuted &&
				result.IsError && result.Execution == nil && result.ToolCallID != "" &&
				failedIDs[result.ToolCallID] == 1 && failedCalls[failedCallIdentity{result.ToolCallID, result.OriginalToolCallID, result.ToolName}] == 1 {
				continue
			}
			if toolResult, ok := convertToolResultMessageToPigo(message); ok {
				converted = append(converted, toolResult)
			}
		}
	}
	return converted
}

func convertUserMessageToPigo(message Message) (pigo.Message, bool) {
	if len(message.Parts) == 0 {
		return nil, false
	}

	if len(message.Parts) == 1 && message.Parts[0].Type == PartTypeText {
		text := strings.TrimSpace(message.Parts[0].Text)
		if text == "" {
			return nil, false
		}
		return pigo.UserMessage{
			Content:   text,
			Timestamp: message.Timestamp,
		}, true
	}

	content := convertPartsToPigoBlocks(message.Parts)
	if len(content) == 0 {
		return nil, false
	}

	return pigo.UserMessage{
		Content:   content,
		Timestamp: message.Timestamp,
	}, true
}

func convertAssistantMessageToPigo(message Message) pigo.Message {
	content := convertPartsToPigoBlocks(message.Parts)
	for _, call := range message.ToolCalls {
		content = append(content, pigo.ToolCall{
			ID:               providerToolCallID(call),
			Name:             call.Name,
			Namespace:        call.Namespace,
			Arguments:        toolCallArgumentsMap(call),
			ThoughtSignature: call.ThoughtSignature,
		})
	}

	return pigo.AssistantMessage{
		Content:       content,
		API:           pigo.API(message.API),
		Provider:      pigo.Provider(message.Provider),
		Model:         message.Model,
		ResponseID:    message.ResponseID,
		ThinkingLevel: pigo.ModelThinkingLevel(message.ThinkingLevel),
		StopReason:    toPigoStopReason(message.StopReason),
		ErrorMessage:  message.ErrorMessage,
		Timestamp:     message.Timestamp,
	}
}

func convertToolResultMessageToPigo(message Message) (pigo.Message, bool) {
	if message.ToolResult == nil {
		return nil, false
	}

	toolCallID := strings.TrimSpace(message.ToolResult.OriginalToolCallID)
	if toolCallID == "" {
		toolCallID = strings.TrimSpace(message.ToolResult.ToolCallID)
	}
	if toolCallID == "" {
		return nil, false
	}

	content := convertPartsToPigoBlocks(message.ToolResult.Content)
	return pigo.ToolResultMessage{
		ToolCallID: toolCallID,
		ToolName:   message.ToolResult.ToolName,
		Content:    content,
		IsError:    message.ToolResult.IsError,
		Timestamp:  message.Timestamp,
	}, true
}

func convertPartsToPigoBlocks(parts []Part) []pigo.ContentBlock {
	if len(parts) == 0 {
		return nil
	}

	blocks := make([]pigo.ContentBlock, 0, len(parts))
	for _, part := range parts {
		switch part.Type {
		case PartTypeText:
			if strings.TrimSpace(part.Text) == "" && part.Signature == "" {
				continue
			}
			blocks = append(blocks, pigo.TextContent{
				Text:          part.Text,
				TextSignature: part.Signature,
				SignatureOnly: part.SignatureOnly,
			})
		case PartTypeThinking:
			if strings.TrimSpace(part.Text) == "" && strings.TrimSpace(part.Signature) == "" && !part.Redacted {
				continue
			}
			blocks = append(blocks, pigo.ThinkingContent{
				Thinking:          part.Text,
				ThinkingSignature: part.Signature,
				SignatureOnly:     part.SignatureOnly,
				Redacted:          part.Redacted,
			})
		case PartTypeImage:
			if strings.TrimSpace(part.Data) == "" || strings.TrimSpace(part.MIMEType) == "" {
				continue
			}
			blocks = append(blocks, pigo.ImageContent{
				Data:     part.Data,
				MIMEType: part.MIMEType,
			})
		}
	}
	return blocks
}

func convertToolsToPigo(tools []ToolDefinition) []pigo.Tool {
	if len(tools) == 0 {
		return nil
	}

	converted := make([]pigo.Tool, 0, len(tools))
	for _, tool := range tools {
		converted = append(converted, pigo.Tool{
			Name:                tool.Name,
			Description:         tool.Description,
			Parameters:          cloneStringAnyMap(tool.Parameters),
			OutputSchema:        cloneStringAnyMap(tool.OutputSchema),
			ConstrainedSampling: tool.ConstrainedSampling.Clone(),
		})
	}
	return converted
}

func convertPigoAssistantEvent(event pigo.AssistantMessageEvent) AssistantEvent {
	converted := AssistantEvent{
		Type:         fromPigoAssistantEventType(event.Type),
		Delta:        event.Delta,
		ContentIndex: event.ContentIndex,
		Reason:       fromPigoStopReason(event.Reason),
	}

	switch event.Type {
	case pigo.AssistantMessageEventDone:
		converted.Message = convertPigoAssistantMessage(event.Message)
		if converted.Message.StopReason == StopReasonError {
			converted.Type = AssistantEventError
			converted.Reason = StopReasonError
		}
	case pigo.AssistantMessageEventError:
		converted.Message = convertPigoAssistantSnapshot(event.Error)
	default:
		converted.Message = convertPigoAssistantSnapshot(event.Partial)
	}

	if event.ToolCall.Name != "" || event.ToolCall.ID != "" {
		toolCall := convertPigoToolCall(event.ToolCall)
		converted.ToolCall = &toolCall
	}

	return converted
}

func convertPigoAssistantMessage(message pigo.AssistantMessage) Message {
	converted := convertPigoAssistantSnapshot(message)
	// Validate completed provider input while its original member names are
	// still available. A map alone cannot distinguish the two destinations
	// of a duplicate path. Never persist discarded wire values in history.
	// Failed and truncated calls already follow the engine's nonexecution path.
	if !isErrorAssistantMessage(converted) && converted.StopReason != StopReasonLength {
		if err := validateProviderToolArguments(message.Content); err != nil {
			converted.ToolCalls = nil
			converted.StopReason = StopReasonError
			converted.ErrorMessage = "agent: invalid provider tool arguments: " + err.Error()
			return converted
		}
	}
	converted.Metadata = pigoContextObservationMetadata(message)
	return converted
}

func validateProviderToolArguments(blocks []pigo.ContentBlock) error {
	for _, block := range blocks {
		call, ok := block.(pigo.ToolCall)
		if !ok || call.RawArguments == "" {
			continue
		}
		if err := jsontext.ValidateObject([]byte(call.RawArguments), 128); err != nil {
			return err
		}
	}
	return nil
}

func convertPigoAssistantSnapshot(message pigo.AssistantMessage) Message {
	parts := make([]Part, 0, len(message.Content))
	toolCalls := make([]ToolCall, 0, len(message.Content))
	for _, block := range message.Content {
		switch typed := block.(type) {
		case pigo.TextContent:
			parts = append(parts, Part{
				Type:          PartTypeText,
				Text:          typed.Text,
				Signature:     typed.TextSignature,
				SignatureOnly: typed.SignatureOnly,
			})
		case pigo.ThinkingContent:
			parts = append(parts, Part{
				Type:          PartTypeThinking,
				Text:          typed.Thinking,
				Signature:     typed.ThinkingSignature,
				SignatureOnly: typed.SignatureOnly,
				Redacted:      typed.Redacted,
			})
		case pigo.ToolCall:
			toolCalls = append(toolCalls, convertPigoToolCall(typed))
		}
	}

	var usage *Usage
	if message.UsageReported {
		usage = convertPigoUsage(message.Usage)
	}

	return Message{
		Role:          RoleAssistant,
		Parts:         parts,
		ToolCalls:     toolCalls,
		Timestamp:     message.Timestamp,
		API:           string(message.API),
		Provider:      string(message.Provider),
		Model:         message.Model,
		ResponseID:    message.ResponseID,
		ThinkingLevel: ThinkingLevel(message.ThinkingLevel),
		Usage:         usage,
		StopReason:    fromPigoStopReason(message.StopReason),
		ErrorMessage:  message.ErrorMessage,
	}
}

func convertPigoUsage(usage pigo.Usage) *Usage {
	if usage.Input < 0 || usage.Output < 0 || usage.CacheRead < 0 || usage.CacheWrite < 0 || usage.TotalTokens < 0 {
		return nil
	}
	return &Usage{
		InputTokens:      int64(usage.Input),
		OutputTokens:     int64(usage.Output),
		CacheReadTokens:  int64(usage.CacheRead),
		CacheWriteTokens: int64(usage.CacheWrite),
		TotalTokens:      int64(usage.TotalTokens),
	}
}

func convertPigoToolCall(call pigo.ToolCall) ToolCall {
	converted := ToolCall{
		ID:               call.ID,
		OriginalID:       call.ID,
		Name:             call.Name,
		Namespace:        call.Namespace,
		Arguments:        marshalRawJSON(call.Arguments),
		ParsedArgs:       cloneToolArgumentMap(call.Arguments),
		ThoughtSignature: call.ThoughtSignature,
	}

	return converted
}

func providerToolCallID(call ToolCall) string {
	if strings.TrimSpace(call.OriginalID) != "" {
		return call.OriginalID
	}
	return call.ID
}

func toolCallArgumentsMap(call ToolCall) map[string]any {
	// Match execution precedence, including an explicitly empty parsed object.
	if call.ParsedArgs != nil {
		return cloneToolArgumentMap(call.ParsedArgs)
	}
	if len(call.Arguments) == 0 {
		return nil
	}

	if checkRawArgumentUnicode(call.Arguments) != nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(call.Arguments))
	decoder.UseNumber()
	var parsed map[string]any
	if err := decoder.Decode(&parsed); err != nil {
		return nil
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil
	}
	return parsed
}

func toPigoAuthConfigs(provider pigo.Provider, config *ProviderAuthConfig) map[pigo.Provider]pigo.AuthConfig {
	if config == nil {
		return nil
	}

	authType := pigo.AuthType(config.Type)
	if authType == "" {
		return nil
	}

	return map[pigo.Provider]pigo.AuthConfig{
		provider: {
			Type:   authType,
			APIKey: config.APIKey,
			OAuth:  toPigoOAuthCredentials(config.OAuth),
		},
	}
}

func toPigoOAuthCredentials(credentials *OAuthCredentials) *pigo.OAuthCredentials {
	if credentials == nil {
		return nil
	}

	return &pigo.OAuthCredentials{
		AccessToken:  credentials.AccessToken,
		RefreshToken: credentials.RefreshToken,
		ExpiresUnix:  credentials.ExpiresUnix,
	}
}

func toPigoTransport(transport Transport) pigo.Transport {
	switch transport {
	case TransportWebSocket:
		return pigo.TransportWebSocket
	case TransportWebSocketCached:
		return pigo.TransportWebSocketCached
	case TransportAuto:
		return pigo.TransportAuto
	default:
		return pigo.TransportSSE
	}
}

func toPigoThinkingLevel(level ThinkingLevel) pigo.ThinkingLevel {
	switch level {
	case ThinkingMinimal:
		return pigo.ThinkingLevelMinimal
	case ThinkingLow:
		return pigo.ThinkingLevelLow
	case ThinkingMedium:
		return pigo.ThinkingLevelMedium
	case ThinkingHigh:
		return pigo.ThinkingLevelHigh
	case ThinkingXHigh:
		return pigo.ThinkingLevelXHigh
	case ThinkingMax:
		return pigo.ThinkingLevelMax
	default:
		return ""
	}
}

func toPigoThinkingBudgets(budgets ThinkingBudgets) pigo.ThinkingBudgets {
	return pigo.ThinkingBudgets{
		Minimal: budgets[ThinkingMinimal],
		Low:     budgets[ThinkingLow],
		Medium:  budgets[ThinkingMedium],
		High:    budgets[ThinkingHigh],
	}
}

func toPigoStopReason(reason StopReason) pigo.StopReason {
	switch reason {
	case StopReasonStop:
		return pigo.StopReasonStop
	case StopReasonLength:
		return pigo.StopReasonLength
	case StopReasonToolUse:
		return pigo.StopReasonToolUse
	case StopReasonError:
		return pigo.StopReasonError
	case StopReasonAborted:
		return pigo.StopReasonAborted
	default:
		return ""
	}
}

func fromPigoStopReason(reason pigo.StopReason) StopReason {
	switch reason {
	case pigo.StopReasonStop:
		return StopReasonStop
	case pigo.StopReasonLength:
		return StopReasonLength
	case pigo.StopReasonToolUse:
		return StopReasonToolUse
	case pigo.StopReasonError:
		return StopReasonError
	case pigo.StopReasonAborted:
		return StopReasonAborted
	default:
		return ""
	}
}

func fromPigoAssistantEventType(eventType pigo.AssistantMessageEventType) AssistantEventType {
	switch eventType {
	case pigo.AssistantMessageEventStart:
		return AssistantEventStart
	case pigo.AssistantMessageEventTextStart:
		return AssistantEventTextStart
	case pigo.AssistantMessageEventTextDelta:
		return AssistantEventTextDelta
	case pigo.AssistantMessageEventTextEnd:
		return AssistantEventTextEnd
	case pigo.AssistantMessageEventThinkingStart:
		return AssistantEventThinkingStart
	case pigo.AssistantMessageEventThinkingDelta:
		return AssistantEventThinkingDelta
	case pigo.AssistantMessageEventThinkingEnd:
		return AssistantEventThinkingEnd
	case pigo.AssistantMessageEventToolCallStart:
		return AssistantEventToolCallStart
	case pigo.AssistantMessageEventToolCallDelta:
		return AssistantEventToolCallDelta
	case pigo.AssistantMessageEventToolCallEnd:
		return AssistantEventToolCallEnd
	case pigo.AssistantMessageEventDone:
		return AssistantEventDone
	case pigo.AssistantMessageEventError:
		return AssistantEventError
	default:
		return AssistantEventError
	}
}

func marshalRawJSON(value any) json.RawMessage {
	if value == nil {
		return nil
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return payload
}
