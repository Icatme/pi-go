package pigo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type googleRequest struct {
	Contents          []googleContent         `json:"contents"`
	SystemInstruction *googleContent          `json:"systemInstruction,omitempty"`
	Tools             []googleTool            `json:"tools,omitempty"`
	ToolConfig        *googleToolConfig       `json:"toolConfig,omitempty"`
	GenerationConfig  *googleGenerationConfig `json:"generationConfig,omitempty"`
}

type googleContent struct {
	Role  string       `json:"role"`
	Parts []googlePart `json:"parts"`
}

type googlePart struct {
	Text                string                  `json:"text,omitempty"`
	InlineData          *googleInlineData       `json:"inlineData,omitempty"`
	FunctionCall        *googleFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse    *googleFunctionResponse `json:"functionResponse,omitempty"`
	ExecutableCode      map[string]any          `json:"executableCode,omitempty"`
	CodeExecutionResult map[string]any          `json:"codeExecutionResult,omitempty"`
	Thought             bool                    `json:"thought,omitempty"`
	ThoughtSignature    string                  `json:"thoughtSignature,omitempty"`
	textPresent         bool
}

// Preserve the distinction between a signed empty-text part and a signature-only
// part. Google requires opaque signatures to stay on their original parts.
func (part *googlePart) UnmarshalJSON(data []byte) error {
	type plain googlePart
	var wire plain
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*part = googlePart(wire)
	_, part.textPresent = fields["text"]
	return nil
}

func (part googlePart) MarshalJSON() ([]byte, error) {
	type plain googlePart
	var text *string
	if part.Text != "" || part.textPresent {
		text = &part.Text
	}
	return json.Marshal(struct {
		plain
		Text *string `json:"text,omitempty"`
	}{plain: plain(part), Text: text})
}

type googleInlineData struct {
	MIMEType string `json:"mimeType"`
	Data     string `json:"data"`
}

type googleFunctionCall struct {
	ID           string         `json:"id,omitempty"`
	Name         string         `json:"name"`
	Args         map[string]any `json:"args"`
	rawArguments string         // Inbound evidence only; replay always encodes Args.
}

func (call *googleFunctionCall) UnmarshalJSON(data []byte) error {
	var wire struct {
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	var args map[string]any
	if len(wire.Args) != 0 {
		if err := json.Unmarshal(wire.Args, &args); err != nil {
			return err
		}
	}
	*call = googleFunctionCall{ID: wire.ID, Name: wire.Name, Args: args, rawArguments: string(wire.Args)}
	return nil
}

// FunctionResponsePart only permits media, not arbitrary conversational parts.
type googleFunctionResponsePart struct {
	InlineData *googleInlineData `json:"inlineData,omitempty"`
}

type googleFunctionResponse struct {
	Parts    []googleFunctionResponsePart `json:"parts,omitempty"`
	ID       string                       `json:"id,omitempty"`
	Name     string                       `json:"name"`
	Response map[string]any               `json:"response"`
}

type googleGenerationConfig struct {
	ThinkingConfig     *googleThinkingConfig `json:"thinkingConfig,omitempty"`
	Temperature        *float64              `json:"temperature,omitempty"`
	MaxOutputTokens    int                   `json:"maxOutputTokens,omitempty"`
	ResponseMIMEType   string                `json:"responseMimeType,omitempty"`
	ResponseJSONSchema json.RawMessage       `json:"responseJsonSchema,omitempty"`
}

type googleEmptyObject struct{}

type googleTool struct {
	FunctionDeclarations []googleFunctionDeclaration `json:"functionDeclarations,omitempty"`
	GoogleSearch         *googleEmptyObject          `json:"googleSearch,omitempty"`
	URLContext           *googleEmptyObject          `json:"urlContext,omitempty"`
	CodeExecution        *googleEmptyObject          `json:"codeExecution,omitempty"`
}

type googleFunctionDeclaration struct {
	Name                 string `json:"name"`
	Description          string `json:"description,omitempty"`
	Parameters           any    `json:"parameters,omitempty"`
	ParametersJSONSchema any    `json:"parametersJsonSchema,omitempty"`
}

type googleToolConfig struct {
	FunctionCallingConfig googleFunctionCallingConfig `json:"functionCallingConfig"`
}

type googleFunctionCallingConfig struct {
	Mode string `json:"mode"`
}

type googleThinkingConfig struct {
	IncludeThoughts bool   `json:"includeThoughts,omitempty"`
	ThinkingBudget  *int   `json:"thinkingBudget,omitempty"`
	ThinkingLevel   string `json:"thinkingLevel,omitempty"`
}

type googlePromptFeedback struct {
	BlockReason string `json:"blockReason,omitempty"`
}

type googleStreamChunk struct {
	PromptFeedback *googlePromptFeedback `json:"promptFeedback,omitempty"`
	ModelVersion   string                `json:"modelVersion,omitempty"`
	ResponseID     string                `json:"responseId,omitempty"`
	Candidates     []googleCandidate     `json:"candidates,omitempty"`
	UsageMetadata  *googleUsageMetadata  `json:"usageMetadata,omitempty"`
	Error          *googleErrorPayload   `json:"error,omitempty"`
}

type googleCandidate struct {
	Content      *googleContent `json:"content,omitempty"`
	FinishReason string         `json:"finishReason,omitempty"`
}

type googleUsageMetadata struct {
	PromptTokenCount        int `json:"promptTokenCount,omitempty"`
	CandidatesTokenCount    int `json:"candidatesTokenCount,omitempty"`
	ThoughtsTokenCount      int `json:"thoughtsTokenCount,omitempty"`
	CachedContentTokenCount int `json:"cachedContentTokenCount,omitempty"`
	TotalTokenCount         int `json:"totalTokenCount,omitempty"`
}

type googleErrorPayload struct {
	Message string `json:"message,omitempty"`
	Code    int    `json:"code,omitempty"`
}

type googleStreamState struct {
	CurrentBlock      any
	CurrentBlockIndex int
	ToolCallCounter   int
	pendingCode       map[string][]int // Unmatched executions in wire order for each optional ID.
}

func streamGoogle(model Model, ctx Context, options ProviderStreamOptions) *AssistantMessageEventStream {
	ctx = resolveProviderContext(model, ctx)
	options = normalizeGoogleProviderStreamOptions(model, options)
	stream := newAssistantMessageEventStream()
	stream.setObserver(options.Observer, model)

	response := AssistantMessage{
		API:        model.API,
		Provider:   model.Provider,
		Model:      model.ID,
		StopReason: StopReasonStop,
		Timestamp:  time.Now().UTC(),
	}

	go func() {
		requestBody, err := buildGoogleRequest(model, ctx, options)
		if err != nil {
			applyRequestError(&response, err)
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventError, Reason: response.StopReason, Error: response})
			stream.finish(response)
			return
		}
		payload := any(requestBody)
		if options.OnPayload != nil {
			if next := options.OnPayload(payload, model); next != nil {
				payload = next
			}
		}
		bodyBytes, err := json.Marshal(payload)
		if err != nil {
			response.StopReason = StopReasonError
			response.ErrorMessage = err.Error()
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventError, Reason: response.StopReason, Error: response})
			stream.finish(response)
			return
		}

		requestContext, cancel := providerRequestContext(options.RequestContext, options.TimeoutMs)
		defer cancel()
		requestContext = stream.startRequest(requestContext, payload)
		options.RequestContext = requestContext

		apiKey := options.APIKey
		if apiKey == "" {
			apiKey = ResolveAPIKey(model.Provider, options.Auth)
		}
		if apiKey == "" {
			apiKey = GetEnvAPIKey(model.Provider)
		}
		if apiKey == "" {
			response.StopReason = StopReasonError
			response.ErrorMessage = "missing api key"
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventError, Reason: response.StopReason, Error: response})
			stream.finish(response)
			return
		}

		httpClient := options.HTTPClient
		if httpClient == nil {
			httpClient = http.DefaultClient
		}

		if err := streamGoogleSSE(model, requestContext, httpClient, options, bodyBytes, apiKey, &response, stream); err != nil {
			applyRequestError(&response, err)
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventError, Reason: response.StopReason, Error: response})
			stream.finish(response)
			return
		}
	}()

	return stream
}

func streamSimpleGoogle(model Model, ctx Context, options SimpleStreamOptions) *AssistantMessageEventStream {
	return streamGoogle(model, ctx, BuildProviderStreamOptions(model, options))
}

func buildGoogleRequest(model Model, ctx Context, options ProviderStreamOptions) (googleRequest, error) {
	ctx = resolveProviderContext(model, ctx)
	resolvedOptions, err := resolveGoogleProviderOptions(model, options)
	if err != nil {
		return googleRequest{}, err
	}
	request := googleRequest{
		Contents: convertGoogleMessages(model, ctx),
	}

	if strings.TrimSpace(ctx.SystemPrompt) != "" {
		request.SystemInstruction = &googleContent{
			Role:  "user",
			Parts: []googlePart{{Text: strings.TrimSpace(ctx.SystemPrompt)}},
		}
	}
	if len(ctx.Tools) > 0 {
		request.Tools = convertGoogleTools(model, ctx.Tools)
	}
	if hosted := convertGoogleHostedTools(model, ctx.HostedTools); len(hosted) > 0 {
		request.Tools = append(request.Tools, hosted...)
	}
	if resolvedOptions.ToolChoice != "" {
		request.ToolConfig = &googleToolConfig{
			FunctionCallingConfig: googleFunctionCallingConfig{
				Mode: mapGoogleToolChoice(resolvedOptions.ToolChoice),
			},
		}
	}
	config := &googleGenerationConfig{}
	if resolvedOptions.Temperature != nil {
		config.Temperature = resolvedOptions.Temperature
	}
	if resolvedOptions.MaxTokens > 0 {
		config.MaxOutputTokens = resolvedOptions.MaxTokens
	}
	if thinking := resolvedOptions.Thinking; thinking != nil {
		config.ThinkingConfig = buildGoogleThinkingConfig(thinking)
	}
	if resolvedOptions.ResponseFormat != nil {
		switch resolvedOptions.ResponseFormat.Type {
		case ResponseFormatJSON:
			config.ResponseMIMEType = "application/json"
		case ResponseFormatJSONSchema:
			config.ResponseMIMEType = "application/json"
			config.ResponseJSONSchema = append(json.RawMessage(nil), resolvedOptions.ResponseFormat.JSONSchema...)
		}
	}

	if config.ThinkingConfig != nil || config.Temperature != nil || config.MaxOutputTokens > 0 || config.ResponseMIMEType != "" || len(config.ResponseJSONSchema) > 0 {
		request.GenerationConfig = config
	}

	return request, nil
}

func buildGoogleThinkingConfig(thinking *GoogleThinkingConfig) *googleThinkingConfig {
	if thinking == nil {
		return nil
	}
	config := &googleThinkingConfig{IncludeThoughts: thinking.Enabled}
	if thinking.Level != "" {
		config.ThinkingLevel = thinking.Level
	} else {
		// An explicit zero disables thinking; omitting it leaves the provider default active.
		config.ThinkingBudget = &thinking.BudgetTokens
	}
	return config
}

func mapGoogleToolChoice(choice string) string {
	switch strings.ToLower(strings.TrimSpace(choice)) {
	case "none":
		return "NONE"
	case "any", "required":
		return "ANY"
	case "auto", "":
		return "AUTO"
	default:
		return "AUTO"
	}
}

func convertGoogleMessages(model Model, ctx Context) []googleContent {
	transformed := TransformMessages(ctx.Messages, model, func(id string, _ Model, _ AssistantMessage) string {
		return normalizeGoogleToolCallID(id)
	})

	contents := make([]googleContent, 0, len(transformed))
	for _, message := range transformed {
		switch typed := message.(type) {
		case UserMessage:
			parts := convertGoogleUserContent(typed.Content)
			if len(parts) == 0 {
				continue
			}
			contents = append(contents, googleContent{Role: "user", Parts: parts})
		case AssistantMessage:
			parts := convertGoogleAssistantContent(model, typed)
			if len(parts) == 0 {
				continue
			}
			contents = append(contents, googleContent{Role: "model", Parts: parts})
		case ToolResultMessage:
			parts := convertGoogleToolResultContent(model, typed)
			if len(parts) == 0 {
				continue
			}
			if len(contents) > 0 && contents[len(contents)-1].Role == "user" {
				last := &contents[len(contents)-1]
				last.Parts = append(last.Parts, parts...)
			} else {
				contents = append(contents, googleContent{Role: "user", Parts: parts})
			}
		}
	}
	return contents
}

func convertGoogleUserContent(content any) []googlePart {
	switch typed := content.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		return []googlePart{{Text: typed}}
	case []ContentBlock:
		parts := make([]googlePart, 0, len(typed))
		for _, block := range typed {
			switch b := block.(type) {
			case TextContent:
				if strings.TrimSpace(b.Text) != "" {
					parts = append(parts, googlePart{Text: b.Text})
				}
			case ImageContent:
				parts = append(parts, googlePart{InlineData: &googleInlineData{MIMEType: b.MIMEType, Data: b.Data}})
			}
		}
		return parts
	default:
		return nil
	}
}

func convertGoogleAssistantContent(model Model, message AssistantMessage) []googlePart {
	isSameModel := message.Provider == model.Provider && message.API == model.API && message.Model == model.ID
	parts := make([]googlePart, 0, len(message.Content))

	for _, block := range message.Content {
		switch typed := block.(type) {
		case TextContent:
			sig := resolveThoughtSignature(isSameModel, typed.TextSignature)
			if strings.TrimSpace(typed.Text) == "" && sig == "" {
				continue
			}
			parts = append(parts, googlePart{Text: typed.Text, ThoughtSignature: sig,
				textPresent: sig != "" && !typed.SignatureOnly})
		case ThinkingContent:
			sig := resolveThoughtSignature(isSameModel, typed.ThinkingSignature)
			if strings.TrimSpace(typed.Thinking) == "" && sig == "" {
				continue
			}
			parts = append(parts, googlePart{Text: typed.Thinking, Thought: isSameModel,
				ThoughtSignature: sig, textPresent: sig != "" && !typed.SignatureOnly})
		case ToolCall:
			parts = append(parts, googlePart{
				ThoughtSignature: resolveThoughtSignature(isSameModel, typed.ThoughtSignature),
				FunctionCall: &googleFunctionCall{
					ID:   normalizeGoogleToolCallID(typed.ID),
					Name: typed.Name,
					Args: cloneMap(typed.Arguments),
				},
			})
		}
	}
	return parts
}

func convertGoogleToolResultContent(model Model, message ToolResultMessage) []googlePart {
	blocks := message.Content
	textParts := make([]string, 0)
	hasImages := false
	var imageParts []googlePart

	for _, block := range blocks {
		switch typed := block.(type) {
		case TextContent:
			if strings.TrimSpace(typed.Text) != "" {
				textParts = append(textParts, typed.Text)
			}
		case ImageContent:
			hasImages = true
			if modelSupportsInput(model, InputImage) {
				imageParts = append(imageParts, googlePart{InlineData: &googleInlineData{MIMEType: typed.MIMEType, Data: typed.Data}})
			}
		}
	}

	text := strings.Join(textParts, "\n")
	if text == "" {
		if hasImages {
			text = "(see attached image)"
		} else {
			text = "No result provided"
		}
	}

	response := map[string]any{"output": text}
	if message.IsError {
		response = map[string]any{"error": text}
	}

	parts := []googlePart{{
		FunctionResponse: &googleFunctionResponse{
			ID:       normalizeGoogleToolCallID(message.ToolCallID),
			Name:     message.ToolName,
			Response: response,
		},
	}}
	if len(imageParts) > 0 {
		compat, _ := model.Compat.(*GoogleGenerativeAICompat)
		if compat != nil && compat.SupportsMultimodalFunctionResponses != nil && *compat.SupportsMultimodalFunctionResponses {
			for _, image := range imageParts {
				parts[0].FunctionResponse.Parts = append(parts[0].FunctionResponse.Parts, googleFunctionResponsePart{InlineData: image.InlineData})
			}
		} else {
			parts = append(parts, imageParts...)
		}
	}
	return parts
}

func convertGoogleTools(model Model, tools []Tool) []googleTool {
	if len(tools) == 0 {
		return nil
	}
	declarations := make([]googleFunctionDeclaration, 0, len(tools))
	for _, tool := range tools {
		parameters := tool.Parameters
		if parameters == nil {
			parameters = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		declaration := googleFunctionDeclaration{Name: tool.Name, Description: tool.Description}
		compat, _ := model.Compat.(*GoogleGenerativeAICompat)
		if compat != nil && compat.SupportsParametersJSONSchema != nil && *compat.SupportsParametersJSONSchema {
			declaration.ParametersJSONSchema = parameters
		} else {
			declaration.Parameters = parameters
		}
		declarations = append(declarations, declaration)
	}
	return []googleTool{{FunctionDeclarations: declarations}}
}

func convertGoogleHostedTools(model Model, requested []HostedTool) []googleTool {
	supported := supportedHostedTools(model, requested)
	if len(supported) == 0 {
		return nil
	}
	var tools []googleTool
	seen := map[HostedToolType]bool{}
	for _, tool := range supported {
		if seen[tool.Type] {
			continue
		}
		seen[tool.Type] = true
		switch tool.Type {
		case HostedToolTypeWebSearch:
			tools = append(tools, googleTool{GoogleSearch: &googleEmptyObject{}})
		case HostedToolTypeFetch:
			tools = append(tools, googleTool{URLContext: &googleEmptyObject{}})
		case HostedToolTypeCodeRunner:
			tools = append(tools, googleTool{CodeExecution: &googleEmptyObject{}})
		}
	}
	return tools
}

func normalizeGoogleToolCallID(id string) string {
	return strings.ReplaceAll(id, " ", "_")
}

func resolveThoughtSignature(isSameModel bool, signature string) string {
	if !isSameModel || signature == "" {
		return ""
	}
	return signature
}

// resolveGoogleStreamURL preserves legacy routing unless a base query or fragment
// needs component-wise joining. The transport requires SSE; conflicting explicit
// alt values are configuration errors, never silently overridden.
func resolveGoogleStreamURL(base, modelID string) (string, error) {
	base = strings.TrimSpace(base)
	legacy := strings.TrimRight(base, "/") + "/models/" + modelID + ":streamGenerateContent?alt=sse"
	if !strings.ContainsAny(base, "?#") {
		return legacy, nil
	}
	u, err := url.Parse(base)
	if err != nil || u.Opaque != "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return legacy, nil
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", withProviderFailure(fmt.Errorf("Google streaming URL has an invalid query"), ProviderFailureSDK, "invalid_stream_query")
	}
	if values, exists := query["alt"]; exists {
		for _, value := range values {
			if value != "sse" {
				return "", withProviderFailure(fmt.Errorf("Google streaming URL requires SSE transport"), ProviderFailureSDK, "invalid_stream_query")
			}
		}
	} else {
		if u.RawQuery != "" {
			u.RawQuery += "&"
		}
		u.RawQuery += "alt=sse"
	}
	escaped := strings.TrimRight(u.EscapedPath(), "/") + "/models/" + modelID + ":streamGenerateContent"
	path, err := url.PathUnescape(escaped)
	if err != nil {
		return legacy, nil
	}
	u.Path, u.RawPath = path, escaped
	return u.String(), nil
}

func streamGoogleSSE(model Model, ctx context.Context, client *http.Client, options ProviderStreamOptions, bodyBytes []byte, apiKey string, response *AssistantMessage, stream *AssistantMessageEventStream) error {
	endpoint, err := resolveGoogleStreamURL(model.BaseURL, model.ID)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	request.Header.Set("x-goog-api-key", apiKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream")
	for key, value := range options.Headers {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
			continue
		}
		request.Header.Set(key, value)
	}

	httpResponse, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() {
		_ = httpResponse.Body.Close()
	}()

	if options.OnResponse != nil {
		options.OnResponse(ProviderResponse{Status: httpResponse.StatusCode, Headers: cloneGoogleHTTPHeaders(httpResponse.Header)}, model)
	}
	if httpResponse.StatusCode < 200 || httpResponse.StatusCode >= 300 {
		body, readErr := io.ReadAll(httpResponse.Body)
		failure := fmt.Errorf("google upstream returned status %d: %s", httpResponse.StatusCode, parseGoogleErrorMessage(body))
		if readErr != nil {
			failure = fmt.Errorf("%v: %w", failure, readErr)
		}
		return withProviderHTTPStatus(failure, httpResponse.StatusCode)
	}

	state := &googleStreamState{}
	stream.push(AssistantMessageEvent{Type: AssistantMessageEventStart, Partial: *response})
	if err := readSSEStream(httpResponse.Body, func(_ string, data string) (bool, error) {
		if err := observeProviderStreamEvent(data, model, options); err != nil {
			return false, err
		}
		return processGoogleStreamEvent(data, model, response, stream, state)
	}); err != nil {
		return err
	}
	finalizeGoogleResponse(model, response, stream, state)
	return nil
}

func processGoogleStreamEvent(data string, model Model, response *AssistantMessage, stream *AssistantMessageEventStream, state *googleStreamState) (bool, error) {
	if strings.TrimSpace(data) == "" {
		return false, nil
	}

	var chunk googleStreamChunk
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return false, err
	}
	if chunk.Error != nil && strings.TrimSpace(chunk.Error.Message) != "" {
		response.StopReason = StopReasonError
		response.ErrorMessage = chunk.Error.Message
		return true, nil
	}
	if strings.TrimSpace(chunk.ResponseID) != "" {
		response.ResponseID = chunk.ResponseID
	}
	if chunk.ModelVersion != "" {
		response.ResponseModel = chunk.ModelVersion
	}
	if chunk.UsageMetadata != nil {
		if err := applyGoogleUsage(response, model, *chunk.UsageMetadata); err != nil {
			return true, err
		}
	}

	if len(chunk.Candidates) == 0 {
		if chunk.PromptFeedback != nil {
			reason := strings.TrimSpace(chunk.PromptFeedback.BlockReason)
			if reason != "" && reason != "BLOCK_REASON_UNSPECIFIED" {
				response.StopReason = StopReasonError
				response.ErrorMessage = fmt.Sprintf("Google prompt blocked with reason %q", reason)
				return true, nil
			}
		}
		return false, nil
	}
	if chunk.Candidates[0].Content == nil {
		reason := chunk.Candidates[0].FinishReason
		if reason != "" {
			response.StopReason = mapGoogleStopReason(reason, response.Content)
			if response.StopReason == StopReasonError {
				response.ErrorMessage = fmt.Sprintf("Google generation stopped with finish reason %q", reason)
			}
		}
		return false, nil
	}

	candidate := chunk.Candidates[0]
	for _, part := range candidate.Content.Parts {
		if part.ExecutableCode != nil || part.CodeExecutionResult != nil {
			finishGoogleCurrentBlock(response, stream, state)
			state.recordCodeExecution(response, part)
		}
		if part.FunctionCall != nil {
			if state.CurrentBlock != nil {
				finishGoogleCurrentBlock(response, stream, state)
			}
			toolCall := ToolCall{
				ID:               googleToolCallID(part.FunctionCall.ID, part.FunctionCall.Name, state),
				Name:             part.FunctionCall.Name,
				Arguments:        cloneMap(part.FunctionCall.Args),
				RawArguments:     part.FunctionCall.rawArguments,
				ThoughtSignature: part.ThoughtSignature,
			}
			contentIndex := len(response.Content)
			response.Content = append(response.Content, toolCall)
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventToolCallStart, ContentIndex: contentIndex, Partial: cloneAssistantMessage(*response)})
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventToolCallDelta, ContentIndex: contentIndex, Delta: mustJSON(toolCall.Arguments), ToolCall: toolCall, Partial: cloneAssistantMessage(*response)})
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventToolCallEnd, ContentIndex: contentIndex, ToolCall: toolCall, Partial: cloneAssistantMessage(*response)})
			continue
		}

		isThinking := part.Thought
		if part.Text == "" && part.ThoughtSignature == "" {
			continue
		}

		// A signed part is an indivisible replay unit, even when its text is empty.
		// Only consecutive unsigned deltas may share a content block.
		if part.ThoughtSignature != "" || state.CurrentBlock == nil || !googleSameBlockType(state.CurrentBlock, isThinking) {
			finishGoogleCurrentBlock(response, stream, state)
			contentIndex := len(response.Content)
			if isThinking {
				response.Content = append(response.Content, ThinkingContent{Thinking: ""})
				state.CurrentBlock = &ThinkingContent{Thinking: ""}
				stream.push(AssistantMessageEvent{Type: AssistantMessageEventThinkingStart, ContentIndex: contentIndex, Partial: cloneAssistantMessage(*response)})
			} else {
				response.Content = append(response.Content, TextContent{Text: ""})
				state.CurrentBlock = &TextContent{Text: ""}
				stream.push(AssistantMessageEvent{Type: AssistantMessageEventTextStart, ContentIndex: contentIndex, Partial: cloneAssistantMessage(*response)})
			}
			state.CurrentBlockIndex = contentIndex
		}

		if isThinking {
			thinking := state.CurrentBlock.(*ThinkingContent)
			thinking.Thinking += part.Text
			thinking.ThinkingSignature = part.ThoughtSignature
			thinking.SignatureOnly = part.ThoughtSignature != "" && !part.textPresent
			response.Content[state.CurrentBlockIndex] = *thinking
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventThinkingDelta, ContentIndex: state.CurrentBlockIndex, Delta: part.Text, Partial: cloneAssistantMessage(*response)})
		} else {
			text := state.CurrentBlock.(*TextContent)
			text.Text += part.Text
			text.TextSignature = part.ThoughtSignature
			text.SignatureOnly = part.ThoughtSignature != "" && !part.textPresent
			response.Content[state.CurrentBlockIndex] = *text
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventTextDelta, ContentIndex: state.CurrentBlockIndex, Delta: part.Text, Partial: cloneAssistantMessage(*response)})
		}
		if part.ThoughtSignature != "" {
			finishGoogleCurrentBlock(response, stream, state)
		}
	}

	if candidate.FinishReason != "" {
		response.StopReason = mapGoogleStopReason(candidate.FinishReason, response.Content)
		if response.StopReason == StopReasonError {
			response.ErrorMessage = fmt.Sprintf("Google generation stopped with finish reason %q", candidate.FinishReason)
		}
	}

	return false, nil
}

func (state *googleStreamState) recordCodeExecution(response *AssistantMessage, part googlePart) {
	if args := part.ExecutableCode; args != nil {
		id, _ := args["id"].(string)
		if state.pendingCode == nil {
			state.pendingCode = make(map[string][]int)
		}
		state.pendingCode[id] = append(state.pendingCode[id], len(response.HostedToolExecutions))
		response.HostedToolExecutions = append(response.HostedToolExecutions, HostedToolExecution{
			ID: id, Type: HostedToolTypeCodeRunner, Name: string(HostedToolTypeCodeRunner),
			ProviderToolName: "codeExecution", Arguments: args,
		})
	}
	if result := part.CodeExecutionResult; result != nil {
		id, _ := result["id"].(string)
		pending := state.pendingCode[id]
		if len(pending) == 0 {
			response.HostedToolExecutions = append(response.HostedToolExecutions, HostedToolExecution{
				ID: id, Type: HostedToolTypeCodeRunner, Name: string(HostedToolTypeCodeRunner),
				ProviderToolName: "codeExecution", Result: result,
			})
			return
		}
		response.HostedToolExecutions[pending[0]].Result = result
		if len(pending) == 1 {
			delete(state.pendingCode, id)
		} else {
			state.pendingCode[id] = pending[1:]
		}
	}
}

func googleSameBlockType(block any, isThinking bool) bool {
	switch block.(type) {
	case *TextContent:
		return !isThinking
	case *ThinkingContent:
		return isThinking
	default:
		return false
	}
}

func finishGoogleCurrentBlock(response *AssistantMessage, stream *AssistantMessageEventStream, state *googleStreamState) {
	if state.CurrentBlock == nil {
		return
	}
	switch block := state.CurrentBlock.(type) {
	case *TextContent:
		stream.push(AssistantMessageEvent{Type: AssistantMessageEventTextEnd, ContentIndex: state.CurrentBlockIndex, Content: block.Text, Partial: cloneAssistantMessage(*response)})
	case *ThinkingContent:
		stream.push(AssistantMessageEvent{Type: AssistantMessageEventThinkingEnd, ContentIndex: state.CurrentBlockIndex, Content: block.Thinking, Partial: cloneAssistantMessage(*response)})
	}
	state.CurrentBlock = nil
}

func finalizeGoogleResponse(model Model, response *AssistantMessage, stream *AssistantMessageEventStream, state *googleStreamState) {
	finishGoogleCurrentBlock(response, stream, state)
	if response.StopReason == "" {
		response.StopReason = StopReasonStop
	}
	response.Usage.Cost = googleUsageCost(model, response)
	stream.push(AssistantMessageEvent{Type: AssistantMessageEventDone, Reason: response.StopReason, Message: *response})
	stream.finish(*response)
}

func googleToolCallID(id, name string, state *googleStreamState) string {
	if strings.TrimSpace(id) != "" {
		return id
	}
	state.ToolCallCounter++
	return fmt.Sprintf("%s_%d_%d", name, time.Now().UnixMilli(), state.ToolCallCounter)
}

func applyGoogleUsage(response *AssistantMessage, model Model, usage googleUsageMetadata) error {
	for _, count := range []int{usage.PromptTokenCount, usage.CandidatesTokenCount, usage.ThoughtsTokenCount, usage.CachedContentTokenCount, usage.TotalTokenCount} {
		if count < 0 {
			return withProviderFailure(fmt.Errorf("Google usage contains a negative token count"), ProviderFailureParse, "invalid_usage")
		}
	}
	if usage.CachedContentTokenCount > usage.PromptTokenCount || usage.CandidatesTokenCount > math.MaxInt-usage.ThoughtsTokenCount {
		return withProviderFailure(fmt.Errorf("Google usage token counts cannot be represented"), ProviderFailureParse, "invalid_usage")
	}
	response.Usage = Usage{
		Input:       usage.PromptTokenCount - usage.CachedContentTokenCount,
		Output:      usage.CandidatesTokenCount + usage.ThoughtsTokenCount,
		CacheRead:   usage.CachedContentTokenCount,
		CacheWrite:  0,
		TotalTokens: usage.TotalTokenCount,
	}
	response.UsageReported = true
	response.Usage.Cost = googleUsageCost(model, response)
	return nil
}

func googleUsageCost(model Model, response *AssistantMessage) UsageCost {
	if model.Provider != "google" {
		return CalculateCost(model, response.Usage)
	}
	catalog := resolveProviderModule("google").Models
	entry, registered := catalog[model.ID]
	// Preserve prices explicitly set by callers or their gateways.
	if !registered || model.Cost != entry.Cost || !slices.Equal(model.CostTiers, entry.CostTiers) {
		return CalculateCost(model, response.Usage)
	}
	if strings.HasSuffix(model.ID, "-latest") {
		if resolved, ok := catalog[strings.TrimPrefix(response.ResponseModel, "models/")]; ok {
			model = resolved
		}
	}
	// A resident process can serve requests on both sides of the price change.
	switch model.ID {
	case "gemini-3.5-flash", "gemini-3.6-flash", "gemini-3.7-flash", "gemini-3.8-flash", "gemini-flash-latest":
		if !response.Timestamp.IsZero() {
			model.Cost = googleFlashRates(response.Timestamp)
		}
	}
	return CalculateCost(model, response.Usage)
}

func mapGoogleStopReason(reason string, content []ContentBlock) StopReason {
	switch strings.ToUpper(strings.TrimSpace(reason)) {
	case "STOP":
		for _, block := range content {
			if _, ok := block.(ToolCall); ok {
				return StopReasonToolUse
			}
		}
		return StopReasonStop
	case "MAX_TOKENS", "CONTINUATION":
		return StopReasonLength
	default:
		return StopReasonError
	}
}

func parseGoogleErrorMessage(body []byte) string {
	var envelope struct {
		Error   *googleErrorPayload `json:"error"`
		Message string              `json:"message"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil {
		if envelope.Error != nil && strings.TrimSpace(envelope.Error.Message) != "" {
			return envelope.Error.Message
		}
		if strings.TrimSpace(envelope.Message) != "" {
			return envelope.Message
		}
	}
	return strings.TrimSpace(string(body))
}

func cloneGoogleHTTPHeaders(headers http.Header) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	result := make(map[string]string, len(headers))
	for key, values := range headers {
		result[key] = strings.Join(values, ",")
	}
	return result
}
