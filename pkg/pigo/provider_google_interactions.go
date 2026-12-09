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
	"sort"
	"strings"
	"time"
)

const (
	googleInteractionsDefaultBaseURL = "https://generativelanguage.googleapis.com/v1beta"
	googleInteractionsAPIRevision    = "2026-05-20"
)

type googleInteractionsRequest struct {
	Model                 string                             `json:"model"`
	Input                 []any                              `json:"input,omitempty"`
	PreviousInteractionID string                             `json:"previous_interaction_id,omitempty"`
	SystemInstruction     string                             `json:"system_instruction,omitempty"`
	Tools                 []googleInteractionTool            `json:"tools,omitempty"`
	GenerationConfig      *googleInteractionGenerationConfig `json:"generation_config,omitempty"`
	ResponseFormat        *googleInteractionResponseFormat   `json:"response_format,omitempty"`
	ServiceTier           string                             `json:"service_tier,omitempty"`
	Store                 *bool                              `json:"store,omitempty"`
	Stream                bool                               `json:"stream"`
}

type googleInteractionContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MIMEType string `json:"mime_type,omitempty"`
}

type googleInteractionUserInputStep struct {
	Type    string                     `json:"type"`
	Content []googleInteractionContent `json:"content,omitempty"`
}

type googleInteractionModelOutputStep struct {
	Type    string                     `json:"type"`
	Content []googleInteractionContent `json:"content,omitempty"`
}

type googleInteractionThoughtStep struct {
	Type      string                     `json:"type"`
	Signature string                     `json:"signature,omitempty"`
	Summary   []googleInteractionContent `json:"summary,omitempty"`
}

type googleInteractionFunctionCallStep struct {
	Type      string         `json:"type"`
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type googleInteractionFunctionResultStep struct {
	Type    string `json:"type"`
	CallID  string `json:"call_id"`
	Name    string `json:"name,omitempty"`
	IsError *bool  `json:"is_error,omitempty"`
	Result  any    `json:"result"`
}

type googleInteractionSystemInputStep struct {
	Type         string                     `json:"type"`
	Content      []googleInteractionContent `json:"content,omitempty"`
	AddedTools   []googleInteractionTool    `json:"added_tools,omitempty"`
	RemovedTools []googleInteractionTool    `json:"removed_tools,omitempty"`
}

type googleInteractionTool struct {
	Type        string `json:"type"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters,omitempty"`
}

type googleInteractionGenerationConfig struct {
	Temperature                 *float64 `json:"temperature,omitempty"`
	TopP                        *float64 `json:"top_p,omitempty"`
	MaxOutputTokens             int      `json:"max_output_tokens,omitempty"`
	ThinkingLevel               string   `json:"thinking_level,omitempty"`
	ThinkingSummaries           string   `json:"thinking_summaries,omitempty"`
	ToolChoice                  string   `json:"tool_choice,omitempty"`
	StreamFunctionCallArguments *bool    `json:"stream_function_call_arguments,omitempty"`
}

type googleInteractionResponseFormat struct {
	Type     string          `json:"type"`
	MIMEType string          `json:"mime_type,omitempty"`
	Schema   json.RawMessage `json:"schema,omitempty"`
}

type googleInteractionUsage struct {
	TotalInputTokens   int `json:"total_input_tokens,omitempty"`
	TotalCachedTokens  int `json:"total_cached_tokens,omitempty"`
	TotalOutputTokens  int `json:"total_output_tokens,omitempty"`
	TotalThoughtTokens int `json:"total_thought_tokens,omitempty"`
	TotalTokens        int `json:"total_tokens,omitempty"`
}

type googleInteractionError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

type googleInteractionWireStep struct {
	Type      string                     `json:"type"`
	ID        string                     `json:"id,omitempty"`
	CallID    string                     `json:"call_id,omitempty"`
	Name      string                     `json:"name,omitempty"`
	Signature string                     `json:"signature,omitempty"`
	Content   []googleInteractionContent `json:"content,omitempty"`
	Summary   []googleInteractionContent `json:"summary,omitempty"`
	Arguments json.RawMessage            `json:"arguments,omitempty"`
	Result    json.RawMessage            `json:"result,omitempty"`
	IsError   *bool                      `json:"is_error,omitempty"`
	Error     *googleInteractionError    `json:"error,omitempty"`
}

type googleInteractionResource struct {
	ID                string                      `json:"id,omitempty"`
	Model             string                      `json:"model,omitempty"`
	Status            string                      `json:"status,omitempty"`
	ContinuationToken string                      `json:"continuation_token,omitempty"`
	Steps             []googleInteractionWireStep `json:"steps,omitempty"`
	Usage             *googleInteractionUsage     `json:"usage,omitempty"`
	Errors            []googleInteractionError    `json:"errors,omitempty"`
}

type googleInteractionWireDelta struct {
	Type      string                    `json:"type"`
	Text      string                    `json:"text,omitempty"`
	Arguments json.RawMessage           `json:"arguments,omitempty"`
	Result    json.RawMessage           `json:"result,omitempty"`
	IsError   *bool                     `json:"is_error,omitempty"`
	Signature string                    `json:"signature,omitempty"`
	Content   *googleInteractionContent `json:"content,omitempty"`
}

type googleInteractionSSEEvent struct {
	EventType     string                      `json:"event_type"`
	EventID       string                      `json:"event_id,omitempty"`
	Index         int                         `json:"index"`
	InteractionID string                      `json:"interaction_id,omitempty"`
	Status        string                      `json:"status,omitempty"`
	Interaction   *googleInteractionResource  `json:"interaction,omitempty"`
	Step          *googleInteractionWireStep  `json:"step,omitempty"`
	Delta         *googleInteractionWireDelta `json:"delta,omitempty"`
	Usage         *googleInteractionUsage     `json:"usage,omitempty"`
	StepUsage     *googleInteractionUsage     `json:"step_usage,omitempty"`
	Error         *googleInteractionError     `json:"error,omitempty"`
}

type googleInteractionStepState struct {
	stepType     string
	contentIndex int
	closed       bool
	hostedIndex  int
	rawArgs      strings.Builder
}

type googleInteractionsStreamState struct {
	steps           map[int]*googleInteractionStepState
	hostedByCallID  map[string]int
	toolCallCounter int
	lastStatus      string
}

func newGoogleInteractionsStreamState() *googleInteractionsStreamState {
	return &googleInteractionsStreamState{
		steps:          make(map[int]*googleInteractionStepState),
		hostedByCallID: make(map[string]int),
	}
}

func streamGoogleInteractions(model Model, ctx Context, options ProviderStreamOptions) *AssistantMessageEventStream {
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
		requestBody, err := buildGoogleInteractionsRequest(model, ctx, options)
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

		if err := streamGoogleInteractionsSSE(model, requestContext, httpClient, options, bodyBytes, apiKey, &response, stream); err != nil {
			applyRequestError(&response, err)
			stream.push(AssistantMessageEvent{Type: AssistantMessageEventError, Reason: response.StopReason, Error: response})
			stream.finish(response)
			return
		}
	}()

	return stream
}

func streamSimpleGoogleInteractions(model Model, ctx Context, options SimpleStreamOptions) *AssistantMessageEventStream {
	return streamGoogleInteractions(model, ctx, BuildProviderStreamOptions(model, options))
}

func buildGoogleInteractionsRequest(model Model, ctx Context, options ProviderStreamOptions) (googleInteractionsRequest, error) {
	ctx = resolveProviderContext(model, ctx)
	resolvedOptions, err := resolveGoogleProviderOptions(model, options)
	if err != nil {
		return googleInteractionsRequest{}, err
	}
	if resolvedOptions.ParallelToolCalls != nil && !*resolvedOptions.ParallelToolCalls {
		return googleInteractionsRequest{}, fmt.Errorf("Google Interactions does not support disabling parallel tool calls")
	}

	compat, _ := model.Compat.(*GoogleInteractionsCompat)
	nativeSystem := supportsTranscriptSystemMessages(model)

	systemInstruction := strings.TrimSpace(ctx.SystemPrompt)
	initialTools := ctx.Tools
	messages := ctx.Messages
	if nativeSystem {
		if initial := GetInitialSystemMessage(messages); initial != nil {
			systemInstruction = strings.TrimSpace(GetSystemMessageText(*initial))
			initialTools = initial.ToolsAdded
			messages = WithoutInitialSystemMessage(messages)
		} else {
			systemInstruction = ""
			initialTools = nil
		}
	}

	steps := convertGoogleInteractionsMessages(model, messages, nativeSystem)
	tools := convertGoogleInteractionsTools(initialTools)
	hasFunctionTools := len(tools) > 0 || (nativeSystem && len(GetCurrentTools(ctx.Messages)) > 0)
	if hosted := convertGoogleInteractionsHostedTools(model, ctx.HostedTools); len(hosted) > 0 {
		tools = append(tools, hosted...)
	}

	request := googleInteractionsRequest{
		Model:                 model.ID,
		Input:                 steps,
		PreviousInteractionID: strings.TrimSpace(resolvedOptions.PreviousResponseID),
		SystemInstruction:     systemInstruction,
		Tools:                 tools,
		ServiceTier:           strings.TrimSpace(resolvedOptions.ServiceTier),
		Stream:                true,
	}
	if compat != nil && compat.Store != nil {
		store := *compat.Store
		request.Store = &store
	}

	config := &googleInteractionGenerationConfig{}
	if resolvedOptions.Temperature != nil {
		config.Temperature = resolvedOptions.Temperature
	}
	if resolvedOptions.TopP != nil {
		config.TopP = resolvedOptions.TopP
	}
	if resolvedOptions.MaxTokens > 0 {
		config.MaxOutputTokens = resolvedOptions.MaxTokens
	}
	if thinking := resolvedOptions.Thinking; thinking != nil {
		if thinking.Level != "" {
			config.ThinkingLevel = strings.ToLower(thinking.Level)
		}
		if thinking.Enabled {
			config.ThinkingSummaries = "auto"
		} else {
			config.ThinkingSummaries = "none"
		}
	}
	if resolvedOptions.ToolChoice != "" {
		config.ToolChoice = mapGoogleInteractionsToolChoice(resolvedOptions.ToolChoice)
	}
	if compat != nil && compat.StreamFunctionCallArguments != nil {
		streamArgs := *compat.StreamFunctionCallArguments
		config.StreamFunctionCallArguments = &streamArgs
	} else if hasFunctionTools {
		streamArgs := true
		config.StreamFunctionCallArguments = &streamArgs
	}
	if config.Temperature != nil || config.TopP != nil || config.MaxOutputTokens > 0 ||
		config.ThinkingLevel != "" || config.ThinkingSummaries != "" || config.ToolChoice != "" ||
		config.StreamFunctionCallArguments != nil {
		request.GenerationConfig = config
	}

	if resolvedOptions.ResponseFormat != nil {
		switch resolvedOptions.ResponseFormat.Type {
		case ResponseFormatJSON:
			request.ResponseFormat = &googleInteractionResponseFormat{
				Type:     "text",
				MIMEType: "application/json",
			}
		case ResponseFormatJSONSchema:
			request.ResponseFormat = &googleInteractionResponseFormat{
				Type:     "text",
				MIMEType: "application/json",
				Schema:   append(json.RawMessage(nil), resolvedOptions.ResponseFormat.JSONSchema...),
			}
		}
	}

	return request, nil
}

func mapGoogleInteractionsToolChoice(choice string) string {
	switch strings.ToLower(strings.TrimSpace(choice)) {
	case "none":
		return "none"
	case "any", "required":
		return "any"
	case "validated":
		return "validated"
	case "auto", "":
		return "auto"
	default:
		return "auto"
	}
}

func convertGoogleInteractionsTools(tools []Tool) []googleInteractionTool {
	if len(tools) == 0 {
		return nil
	}
	result := make([]googleInteractionTool, 0, len(tools))
	for _, tool := range tools {
		parameters := tool.Parameters
		if parameters == nil {
			parameters = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		result = append(result, googleInteractionTool{
			Type:        "function",
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  parameters,
		})
	}
	return result
}

func convertGoogleInteractionsHostedTools(model Model, requested []HostedTool) []googleInteractionTool {
	supported := supportedHostedTools(model, requested)
	if len(supported) == 0 {
		return nil
	}
	var tools []googleInteractionTool
	seen := map[HostedToolType]bool{}
	for _, tool := range supported {
		if seen[tool.Type] {
			continue
		}
		seen[tool.Type] = true
		switch tool.Type {
		case HostedToolTypeWebSearch:
			tools = append(tools, googleInteractionTool{Type: "google_search"})
		case HostedToolTypeFetch:
			tools = append(tools, googleInteractionTool{Type: "url_context"})
		case HostedToolTypeCodeRunner:
			tools = append(tools, googleInteractionTool{Type: "code_execution"})
		}
	}
	return tools
}

func convertGoogleInteractionsMessages(model Model, messages []Message, nativeSystem bool) []any {
	transformed := TransformMessages(messages, model, func(id string, _ Model, _ AssistantMessage) string {
		return normalizeGoogleToolCallID(id)
	})

	steps := make([]any, 0, len(transformed))
	for _, message := range transformed {
		switch typed := message.(type) {
		case SystemMessage:
			if !nativeSystem {
				continue
			}
			step := convertGoogleInteractionsSystemStep(typed)
			if len(step.Content) == 0 && len(step.AddedTools) == 0 && len(step.RemovedTools) == 0 {
				continue
			}
			steps = append(steps, step)
		case UserMessage:
			content := convertGoogleInteractionsUserContent(typed.Content)
			if len(content) == 0 {
				continue
			}
			steps = append(steps, googleInteractionUserInputStep{
				Type:    "user_input",
				Content: content,
			})
		case AssistantMessage:
			steps = append(steps, convertGoogleInteractionsAssistantSteps(model, typed)...)
		case ToolResultMessage:
			steps = append(steps, convertGoogleInteractionsToolResultStep(model, typed))
		}
	}
	return steps
}

func convertGoogleInteractionsSystemStep(message SystemMessage) googleInteractionSystemInputStep {
	step := googleInteractionSystemInputStep{
		Type: "system_input",
	}
	if text := strings.TrimSpace(RenderSystemMessageUpdate(message)); text != "" {
		step.Content = []googleInteractionContent{{Type: "text", Text: text}}
	}
	if len(message.ToolsAdded) > 0 {
		step.AddedTools = convertGoogleInteractionsTools(message.ToolsAdded)
	}
	if len(message.ToolsRemoved) > 0 {
		step.RemovedTools = make([]googleInteractionTool, 0, len(message.ToolsRemoved))
		for _, ref := range message.ToolsRemoved {
			if strings.TrimSpace(ref.Name) == "" {
				continue
			}
			step.RemovedTools = append(step.RemovedTools, googleInteractionTool{
				Type: "function",
				Name: ref.Name,
			})
		}
	}
	return step
}

func convertGoogleInteractionsUserContent(content any) []googleInteractionContent {
	switch typed := content.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		return []googleInteractionContent{{Type: "text", Text: typed}}
	case []ContentBlock:
		blocks := make([]googleInteractionContent, 0, len(typed))
		for _, block := range typed {
			switch b := block.(type) {
			case TextContent:
				if strings.TrimSpace(b.Text) != "" {
					blocks = append(blocks, googleInteractionContent{Type: "text", Text: b.Text})
				}
			case ImageContent:
				blocks = append(blocks, googleInteractionContent{
					Type:     "image",
					Data:     b.Data,
					MIMEType: b.MIMEType,
				})
			}
		}
		return blocks
	default:
		return nil
	}
}

func convertGoogleInteractionsAssistantSteps(model Model, message AssistantMessage) []any {
	isSameModel := message.Provider == model.Provider && message.API == model.API && message.Model == model.ID
	steps := make([]any, 0, len(message.Content))
	var pendingOutput []googleInteractionContent

	flushOutput := func() {
		if len(pendingOutput) == 0 {
			return
		}
		steps = append(steps, googleInteractionModelOutputStep{
			Type:    "model_output",
			Content: pendingOutput,
		})
		pendingOutput = nil
	}

	for _, block := range message.Content {
		switch typed := block.(type) {
		case ThinkingContent:
			sig := resolveThoughtSignature(isSameModel, typed.ThinkingSignature)
			hasText := strings.TrimSpace(typed.Thinking) != ""
			if !hasText && sig == "" {
				continue
			}
			if isSameModel {
				flushOutput()
				thought := googleInteractionThoughtStep{
					Type:      "thought",
					Signature: sig,
				}
				if hasText {
					thought.Summary = []googleInteractionContent{{Type: "text", Text: typed.Thinking}}
				}
				steps = append(steps, thought)
			} else if hasText {
				pendingOutput = append(pendingOutput, googleInteractionContent{Type: "text", Text: typed.Thinking})
			}
		case TextContent:
			if strings.TrimSpace(typed.Text) == "" {
				continue
			}
			pendingOutput = append(pendingOutput, googleInteractionContent{Type: "text", Text: typed.Text})
		case ToolCall:
			flushOutput()
			args := cloneMap(typed.Arguments)
			if args == nil {
				args = map[string]any{}
			}
			steps = append(steps, googleInteractionFunctionCallStep{
				Type:      "function_call",
				ID:        normalizeGoogleToolCallID(typed.ID),
				Name:      typed.Name,
				Arguments: args,
			})
		}
	}
	flushOutput()
	return steps
}

func convertGoogleInteractionsToolResultStep(model Model, message ToolResultMessage) googleInteractionFunctionResultStep {
	textParts := make([]string, 0)
	var imageBlocks []googleInteractionContent
	hasImages := false

	for _, block := range message.Content {
		switch typed := block.(type) {
		case TextContent:
			if strings.TrimSpace(typed.Text) != "" {
				textParts = append(textParts, typed.Text)
			}
		case ImageContent:
			hasImages = true
			if modelSupportsInput(model, InputImage) {
				imageBlocks = append(imageBlocks, googleInteractionContent{
					Type:     "image",
					Data:     typed.Data,
					MIMEType: typed.MIMEType,
				})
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

	var result any
	if len(imageBlocks) > 0 {
		subcontent := make([]googleInteractionContent, 0, 1+len(imageBlocks))
		subcontent = append(subcontent, googleInteractionContent{Type: "text", Text: text})
		subcontent = append(subcontent, imageBlocks...)
		result = subcontent
	} else {
		result = text
	}

	step := googleInteractionFunctionResultStep{
		Type:   "function_result",
		CallID: normalizeGoogleToolCallID(message.ToolCallID),
		Name:   message.ToolName,
		Result: result,
	}
	if message.IsError {
		isErr := true
		step.IsError = &isErr
	}
	return step
}

// resolveGoogleInteractionsURL joins /interactions onto the base URL while
// preserving query parameters and fragments component-wise.
func resolveGoogleInteractionsURL(base string) (string, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		base = googleInteractionsDefaultBaseURL
	}
	legacy := strings.TrimRight(base, "/")
	if !strings.HasSuffix(legacy, "/interactions") {
		legacy += "/interactions"
	}
	if !strings.ContainsAny(base, "?#") {
		return legacy, nil
	}
	u, err := url.Parse(base)
	if err != nil || u.Opaque != "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return legacy, nil
	}
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return "", withProviderFailure(fmt.Errorf("Google Interactions URL has an invalid query"), ProviderFailureSDK, "invalid_stream_query")
	}
	escaped := strings.TrimRight(u.EscapedPath(), "/")
	if !strings.HasSuffix(escaped, "/interactions") {
		escaped += "/interactions"
	}
	path, err := url.PathUnescape(escaped)
	if err != nil {
		return legacy, nil
	}
	u.Path, u.RawPath = path, escaped
	return u.String(), nil
}

func streamGoogleInteractionsSSE(
	model Model,
	ctx context.Context,
	client *http.Client,
	options ProviderStreamOptions,
	bodyBytes []byte,
	apiKey string,
	response *AssistantMessage,
	stream *AssistantMessageEventStream,
) error {
	endpoint, err := resolveGoogleInteractionsURL(model.BaseURL)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	request.Header.Set("x-goog-api-key", apiKey)
	request.Header.Set("Api-Revision", googleInteractionsAPIRevision)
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
		failure := fmt.Errorf("google interactions upstream returned status %d: %s", httpResponse.StatusCode, parseGoogleErrorMessage(body))
		if readErr != nil {
			failure = fmt.Errorf("%v: %w", failure, readErr)
		}
		return withProviderHTTPStatus(failure, httpResponse.StatusCode)
	}

	state := newGoogleInteractionsStreamState()
	stream.push(AssistantMessageEvent{Type: AssistantMessageEventStart, Partial: *response})

	if strings.Contains(strings.ToLower(httpResponse.Header.Get("Content-Type")), "application/json") {
		body, readErr := io.ReadAll(httpResponse.Body)
		if readErr != nil {
			return readErr
		}
		if err := processGoogleInteractionsJSONResponse(body, model, response, stream, state); err != nil {
			return err
		}
		finalizeGoogleInteractionsResponse(model, response, stream)
		return nil
	}

	var terminal bool
	if err := readSSEStream(httpResponse.Body, func(_ string, data string) (bool, error) {
		if strings.TrimSpace(data) == "[DONE]" {
			return true, nil
		}
		if strings.TrimSpace(data) == "" {
			return false, nil
		}
		if err := observeProviderStreamEvent(data, model, options); err != nil {
			return false, err
		}
		var err error
		terminal, err = processGoogleInteractionsStreamEvent(data, model, response, stream, state)
		return terminal, err
	}); err != nil {
		return err
	}
	if !terminal {
		return withProviderFailure(fmt.Errorf("Google Interactions stream ended without a terminal event"), ProviderFailureStream, "missing_terminal")
	}
	finalizeGoogleInteractionsResponse(model, response, stream)
	return nil
}

func processGoogleInteractionsJSONResponse(
	body []byte,
	model Model,
	response *AssistantMessage,
	stream *AssistantMessageEventStream,
	state *googleInteractionsStreamState,
) error {
	var interaction googleInteractionResource
	if err := json.Unmarshal(body, &interaction); err != nil {
		return err
	}
	return applyGoogleInteractionCompleted(&interaction, model, response, stream, state)
}

func processGoogleInteractionsStreamEvent(
	data string,
	model Model,
	response *AssistantMessage,
	stream *AssistantMessageEventStream,
	state *googleInteractionsStreamState,
) (bool, error) {
	var event googleInteractionSSEEvent
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		return false, err
	}

	switch event.EventType {
	case "interaction.created":
		if event.Interaction != nil && strings.TrimSpace(event.Interaction.ID) != "" {
			response.ResponseID = event.Interaction.ID
		}
		return false, nil

	case "interaction.status_update":
		if strings.TrimSpace(event.InteractionID) != "" {
			response.ResponseID = event.InteractionID
		}
		if event.Status != "" {
			state.lastStatus = event.Status
		}
		if event.Usage != nil {
			if err := applyGoogleInteractionsUsage(response, model, *event.Usage); err != nil {
				return true, err
			}
		}
		if strings.EqualFold(event.Status, "failed") {
			response.StopReason = StopReasonError
			if response.ErrorMessage == "" {
				response.ErrorMessage = "Google interaction failed"
			}
		}
		return false, nil

	case "step.start":
		if event.Step == nil {
			return false, nil
		}
		return false, handleGoogleInteractionStepStart(event.Index, *event.Step, response, stream, state)

	case "step.delta":
		if event.Delta == nil {
			return false, nil
		}
		return false, handleGoogleInteractionStepDelta(event.Index, *event.Delta, response, stream, state)

	case "step.stop":
		finishGoogleInteractionStep(event.Index, response, stream, state)
		if event.Usage != nil {
			if err := applyGoogleInteractionsUsage(response, model, *event.Usage); err != nil {
				return true, err
			}
		}
		return false, nil

	case "interaction.completed":
		if event.Interaction == nil {
			return true, fmt.Errorf("Google interaction.completed is missing its interaction")
		}
		return true, applyGoogleInteractionCompleted(event.Interaction, model, response, stream, state)

	case "error":
		msg := formatGoogleInteractionError(event.Error)
		if msg == "" {
			msg = "Google interaction stream error"
		}
		response.StopReason = StopReasonError
		response.ErrorMessage = msg
		return true, nil

	default:
		return false, nil
	}
}

func handleGoogleInteractionStepStart(
	index int,
	step googleInteractionWireStep,
	response *AssistantMessage,
	stream *AssistantMessageEventStream,
	state *googleInteractionsStreamState,
) error {
	switch step.Type {
	case "thought":
		contentIndex := len(response.Content)
		thinking := ThinkingContent{
			ThinkingSignature: step.Signature,
			SignatureOnly:     step.Signature != "",
		}
		response.Content = append(response.Content, thinking)
		state.steps[index] = &googleInteractionStepState{
			stepType:     "thought",
			contentIndex: contentIndex,
		}
		stream.push(AssistantMessageEvent{
			Type:         AssistantMessageEventThinkingStart,
			ContentIndex: contentIndex,
			Partial:      cloneAssistantMessage(*response),
		})
		for _, item := range step.Summary {
			if item.Type == "text" && item.Text != "" {
				thinking.Thinking += item.Text
				thinking.SignatureOnly = false
				response.Content[contentIndex] = thinking
				stream.push(AssistantMessageEvent{
					Type:         AssistantMessageEventThinkingDelta,
					ContentIndex: contentIndex,
					Delta:        item.Text,
					Partial:      cloneAssistantMessage(*response),
				})
			}
		}

	case "model_output":
		contentIndex := len(response.Content)
		text := TextContent{}
		response.Content = append(response.Content, text)
		state.steps[index] = &googleInteractionStepState{
			stepType:     "model_output",
			contentIndex: contentIndex,
		}
		stream.push(AssistantMessageEvent{
			Type:         AssistantMessageEventTextStart,
			ContentIndex: contentIndex,
			Partial:      cloneAssistantMessage(*response),
		})
		for _, item := range step.Content {
			if item.Type == "text" && item.Text != "" {
				text.Text += item.Text
				response.Content[contentIndex] = text
				stream.push(AssistantMessageEvent{
					Type:         AssistantMessageEventTextDelta,
					ContentIndex: contentIndex,
					Delta:        item.Text,
					Partial:      cloneAssistantMessage(*response),
				})
			}
		}

	case "function_call":
		contentIndex := len(response.Content)
		id := googleInteractionToolCallID(step.ID, step.Name, state)
		rawArgs := strings.TrimSpace(string(step.Arguments))
		var parsedArgs map[string]any
		if rawArgs != "" && rawArgs != "null" {
			var err error
			parsedArgs, err = decodeGoogleInteractionArguments(rawArgs)
			if err != nil {
				return err
			}
		}
		toolCall := ToolCall{
			ID:           id,
			Name:         step.Name,
			Arguments:    cloneMap(parsedArgs),
			RawArguments: rawArgs,
		}
		response.Content = append(response.Content, toolCall)
		state.steps[index] = &googleInteractionStepState{
			stepType:     "function_call",
			contentIndex: contentIndex,
		}
		stream.push(AssistantMessageEvent{
			Type:         AssistantMessageEventToolCallStart,
			ContentIndex: contentIndex,
			Partial:      cloneAssistantMessage(*response),
		})
		// An empty object on step.start can be a placeholder for arguments_delta.
		// Emit it at step.stop only if no fragments followed.
		if len(parsedArgs) > 0 {
			stream.push(AssistantMessageEvent{
				Type:         AssistantMessageEventToolCallDelta,
				ContentIndex: contentIndex,
				Delta:        rawArgs,
				ToolCall:     toolCall,
				Partial:      cloneAssistantMessage(*response),
			})
		}

	case "google_search_call", "url_context_call", "code_execution_call":
		toolType, providerName := mapGoogleInteractionHostedCallType(step.Type)
		exec := HostedToolExecution{
			ID:               step.ID,
			Type:             toolType,
			Name:             string(toolType),
			ProviderToolName: providerName,
			Arguments:        decodeJSONObjectOrWrap(step.Arguments),
		}
		idx := len(response.HostedToolExecutions)
		response.HostedToolExecutions = append(response.HostedToolExecutions, exec)
		state.steps[index] = &googleInteractionStepState{stepType: step.Type, hostedIndex: idx}
		if step.ID != "" {
			state.hostedByCallID[step.ID] = idx
		}

	case "google_search_result", "url_context_result", "code_execution_result":
		idx, ok := state.hostedByCallID[step.CallID]
		if !ok {
			idx = len(response.HostedToolExecutions)
			toolType, providerName := mapGoogleInteractionHostedResultType(step.Type)
			response.HostedToolExecutions = append(response.HostedToolExecutions, HostedToolExecution{
				ID:               step.CallID,
				Type:             toolType,
				Name:             string(toolType),
				ProviderToolName: providerName,
			})
		}
		state.steps[index] = &googleInteractionStepState{stepType: step.Type, hostedIndex: idx}
		applyGoogleInteractionHostedResult(&response.HostedToolExecutions[idx], step.Result, step.IsError)
	}
	return nil
}

func handleGoogleInteractionStepDelta(
	index int,
	delta googleInteractionWireDelta,
	response *AssistantMessage,
	stream *AssistantMessageEventStream,
	state *googleInteractionsStreamState,
) error {
	switch delta.Type {
	case "text":
		if delta.Text == "" {
			return nil
		}
		stepState, ok := state.steps[index]
		if !ok || stepState.stepType != "model_output" || stepState.closed {
			if err := handleGoogleInteractionStepStart(index, googleInteractionWireStep{Type: "model_output"}, response, stream, state); err != nil {
				return err
			}
			stepState = state.steps[index]
		}
		text := response.Content[stepState.contentIndex].(TextContent)
		text.Text += delta.Text
		response.Content[stepState.contentIndex] = text
		stream.push(AssistantMessageEvent{
			Type:         AssistantMessageEventTextDelta,
			ContentIndex: stepState.contentIndex,
			Delta:        delta.Text,
			Partial:      cloneAssistantMessage(*response),
		})

	case "thought_summary":
		if delta.Content == nil || delta.Content.Type != "text" || delta.Content.Text == "" {
			return nil
		}
		stepState, ok := state.steps[index]
		if !ok || stepState.stepType != "thought" || stepState.closed {
			if err := handleGoogleInteractionStepStart(index, googleInteractionWireStep{Type: "thought"}, response, stream, state); err != nil {
				return err
			}
			stepState = state.steps[index]
		}
		thinking := response.Content[stepState.contentIndex].(ThinkingContent)
		thinking.Thinking += delta.Content.Text
		thinking.SignatureOnly = false
		response.Content[stepState.contentIndex] = thinking
		stream.push(AssistantMessageEvent{
			Type:         AssistantMessageEventThinkingDelta,
			ContentIndex: stepState.contentIndex,
			Delta:        delta.Content.Text,
			Partial:      cloneAssistantMessage(*response),
		})

	case "thought_signature":
		if delta.Signature == "" {
			return nil
		}
		stepState, ok := state.steps[index]
		if !ok || stepState.stepType != "thought" || stepState.closed {
			if err := handleGoogleInteractionStepStart(index, googleInteractionWireStep{Type: "thought"}, response, stream, state); err != nil {
				return err
			}
			stepState = state.steps[index]
		}
		thinking := response.Content[stepState.contentIndex].(ThinkingContent)
		thinking.ThinkingSignature = delta.Signature
		thinking.SignatureOnly = thinking.Thinking == ""
		response.Content[stepState.contentIndex] = thinking

	case "arguments_delta":
		stepState, ok := state.steps[index]
		if !ok || stepState.stepType != "function_call" || stepState.closed {
			return fmt.Errorf("Google arguments_delta has no open function call at step %d", index)
		}
		var fragment string
		if err := json.Unmarshal(delta.Arguments, &fragment); err != nil {
			return err
		}
		if fragment == "" {
			return nil
		}
		toolCall := response.Content[stepState.contentIndex].(ToolCall)
		if stepState.rawArgs.Len() == 0 && len(toolCall.Arguments) != 0 {
			return fmt.Errorf("Google function call has both complete arguments and streamed arguments")
		}
		stepState.rawArgs.WriteString(fragment)
		raw := stepState.rawArgs.String()
		toolCall.RawArguments = raw
		// A fragment may end inside a JSON token. Only the final object is required to parse.
		toolCall.Arguments, _ = decodeGoogleInteractionArguments(raw)
		response.Content[stepState.contentIndex] = toolCall
		stream.push(AssistantMessageEvent{
			Type:         AssistantMessageEventToolCallDelta,
			ContentIndex: stepState.contentIndex,
			Delta:        fragment,
			ToolCall:     toolCall,
			Partial:      cloneAssistantMessage(*response),
		})
	case "google_search_call", "url_context_call", "code_execution_call",
		"google_search_result", "url_context_result", "code_execution_result":
		stepState := state.steps[index]
		if stepState == nil || stepState.stepType != delta.Type || stepState.closed {
			return fmt.Errorf("Google %s delta has no matching open step %d", delta.Type, index)
		}
		exec := &response.HostedToolExecutions[stepState.hostedIndex]
		if strings.HasSuffix(delta.Type, "_call") {
			exec.Arguments = mergeGoogleInteractionHostedDelta(exec.Arguments, decodeJSONObjectOrWrap(delta.Arguments))
		} else {
			applyGoogleInteractionHostedResult(exec, delta.Result, delta.IsError)
		}
	}
	return nil
}

func decodeGoogleInteractionArguments(raw string) (map[string]any, error) {
	raw = strings.Trim(raw, " \n\r\t")
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var args map[string]any
	if err := decoder.Decode(&args); err != nil {
		return nil, err
	}
	if args == nil || decoder.InputOffset() != int64(len(raw)) {
		return nil, fmt.Errorf("Google function call arguments must be a single JSON object")
	}
	return args, nil
}

func applyGoogleInteractionHostedResult(exec *HostedToolExecution, raw json.RawMessage, isError *bool) {
	change := decodeJSONObjectOrWrap(raw)
	if isError != nil {
		if change == nil {
			change = make(map[string]any)
		}
		change["is_error"] = *isError
	}
	exec.Result = mergeGoogleInteractionHostedDelta(exec.Result, change)
}

// Search queries, URLs, and search/fetch results arrive as lists. Code and
// execution output arrive as strings. Other fields, such as language, are scalar metadata.
func mergeGoogleInteractionHostedDelta(current, change map[string]any) map[string]any {
	if current == nil {
		return change
	}
	for key, value := range change {
		switch v := value.(type) {
		case []any:
			prev, _ := current[key].([]any)
			value = append(prev, v...)
		case string:
			if key == "code" || key == "value" {
				prev, _ := current[key].(string)
				value = prev + v
			}
		}
		current[key] = value
	}
	return current
}

func finishGoogleInteractionStep(
	index int,
	response *AssistantMessage,
	stream *AssistantMessageEventStream,
	state *googleInteractionsStreamState,
) {
	stepState, ok := state.steps[index]
	if !ok || stepState.closed {
		return
	}
	stepState.closed = true

	switch stepState.stepType {
	case "model_output":
		text := response.Content[stepState.contentIndex].(TextContent)
		stream.push(AssistantMessageEvent{
			Type:         AssistantMessageEventTextEnd,
			ContentIndex: stepState.contentIndex,
			Content:      text.Text,
			Partial:      cloneAssistantMessage(*response),
		})
	case "thought":
		thinking := response.Content[stepState.contentIndex].(ThinkingContent)
		stream.push(AssistantMessageEvent{
			Type:         AssistantMessageEventThinkingEnd,
			ContentIndex: stepState.contentIndex,
			Content:      thinking.Thinking,
			Partial:      cloneAssistantMessage(*response),
		})
	case "function_call":
		toolCall := response.Content[stepState.contentIndex].(ToolCall)
		if stepState.rawArgs.Len() == 0 && len(toolCall.Arguments) == 0 {
			// No streamed arguments followed the empty placeholder.
			toolCall.Arguments = map[string]any{}
			if toolCall.RawArguments == "" || toolCall.RawArguments == "null" {
				toolCall.RawArguments = "{}"
			}
			response.Content[stepState.contentIndex] = toolCall
			stream.push(AssistantMessageEvent{
				Type:         AssistantMessageEventToolCallDelta,
				ContentIndex: stepState.contentIndex,
				Delta:        toolCall.RawArguments,
				ToolCall:     toolCall,
				Partial:      cloneAssistantMessage(*response),
			})
		}
		stream.push(AssistantMessageEvent{
			Type:         AssistantMessageEventToolCallEnd,
			ContentIndex: stepState.contentIndex,
			ToolCall:     toolCall,
			Partial:      cloneAssistantMessage(*response),
		})
	}
}

func finishAllGoogleInteractionSteps(
	response *AssistantMessage,
	stream *AssistantMessageEventStream,
	state *googleInteractionsStreamState,
) {
	if len(state.steps) == 0 {
		return
	}
	indices := make([]int, 0, len(state.steps))
	for idx := range state.steps {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	for _, idx := range indices {
		finishGoogleInteractionStep(idx, response, stream, state)
	}
}

func applyGoogleInteractionCompleted(
	interaction *googleInteractionResource,
	model Model,
	response *AssistantMessage,
	stream *AssistantMessageEventStream,
	state *googleInteractionsStreamState,
) error {
	if strings.TrimSpace(interaction.ID) != "" {
		response.ResponseID = interaction.ID
	}
	for idx, step := range interaction.Steps {
		if _, streamed := state.steps[idx]; streamed {
			continue
		}
		if err := handleGoogleInteractionStepStart(idx, step, response, stream, state); err != nil {
			return err
		}
		finishGoogleInteractionStep(idx, response, stream, state)
	}
	finishAllGoogleInteractionSteps(response, stream, state)

	if interaction.Usage != nil {
		if err := applyGoogleInteractionsUsage(response, model, *interaction.Usage); err != nil {
			return err
		}
	}

	if interaction.Status != "" {
		state.lastStatus = interaction.Status
	}
	response.StopReason = mapGoogleInteractionsStopReason(state.lastStatus, response.Content)
	if response.StopReason == StopReasonToolUse {
		for _, block := range response.Content {
			if call, ok := block.(ToolCall); ok && call.Arguments == nil {
				return fmt.Errorf("incomplete or invalid Google function call arguments for %q", call.Name)
			}
		}
	}
	if response.StopReason == StopReasonError && response.ErrorMessage == "" {
		if len(interaction.Errors) > 0 {
			response.ErrorMessage = formatGoogleInteractionError(&interaction.Errors[0])
		}
		if response.ErrorMessage == "" {
			response.ErrorMessage = fmt.Sprintf("Google interaction stopped with status %q", state.lastStatus)
		}
	}
	return nil
}

func finalizeGoogleInteractionsResponse(
	model Model,
	response *AssistantMessage,
	stream *AssistantMessageEventStream,
) {
	response.Usage.Cost = CalculateCost(model, response.Usage)
	stream.push(AssistantMessageEvent{Type: AssistantMessageEventDone, Reason: response.StopReason, Message: *response})
	stream.finish(*response)
}

func applyGoogleInteractionsUsage(response *AssistantMessage, model Model, usage googleInteractionUsage) error {
	for _, count := range []int{usage.TotalInputTokens, usage.TotalCachedTokens, usage.TotalOutputTokens, usage.TotalThoughtTokens, usage.TotalTokens} {
		if count < 0 {
			return withProviderFailure(fmt.Errorf("Google Interactions usage contains a negative token count"), ProviderFailureParse, "invalid_usage")
		}
	}
	if usage.TotalCachedTokens > usage.TotalInputTokens || usage.TotalOutputTokens > math.MaxInt-usage.TotalThoughtTokens {
		return withProviderFailure(fmt.Errorf("Google Interactions usage token counts cannot be represented"), ProviderFailureParse, "invalid_usage")
	}
	totalTokens := usage.TotalTokens
	if totalTokens == 0 {
		outSum := usage.TotalOutputTokens + usage.TotalThoughtTokens
		if usage.TotalInputTokens <= math.MaxInt-outSum {
			totalTokens = usage.TotalInputTokens + outSum
		}
	}
	response.Usage = Usage{
		Input:       usage.TotalInputTokens - usage.TotalCachedTokens,
		Output:      usage.TotalOutputTokens + usage.TotalThoughtTokens,
		CacheRead:   usage.TotalCachedTokens,
		CacheWrite:  0,
		TotalTokens: totalTokens,
	}
	response.UsageReported = true
	response.Usage.Cost = CalculateCost(model, response.Usage)
	return nil
}

func mapGoogleInteractionsStopReason(status string, content []ContentBlock) StopReason {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "":
		for _, block := range content {
			if _, ok := block.(ToolCall); ok {
				return StopReasonToolUse
			}
		}
		return StopReasonStop
	case "requires_action":
		for _, block := range content {
			if _, ok := block.(ToolCall); ok {
				return StopReasonToolUse
			}
		}
		return StopReasonStop
	case "incomplete", "requires_continuation", "budget_exceeded":
		return StopReasonLength
	case "cancelled":
		return StopReasonAborted
	default:
		return StopReasonError
	}
}

func googleInteractionToolCallID(id, name string, state *googleInteractionsStreamState) string {
	if strings.TrimSpace(id) != "" {
		return id
	}
	state.toolCallCounter++
	return fmt.Sprintf("%s_%d_%d", name, time.Now().UnixMilli(), state.toolCallCounter)
}

func formatGoogleInteractionError(err *googleInteractionError) string {
	if err == nil {
		return ""
	}
	code := strings.TrimSpace(err.Code)
	msg := strings.TrimSpace(err.Message)
	if code != "" && msg != "" {
		return code + ": " + msg
	}
	if msg != "" {
		return msg
	}
	return code
}

func mapGoogleInteractionHostedCallType(stepType string) (HostedToolType, string) {
	switch stepType {
	case "google_search_call":
		return HostedToolTypeWebSearch, "google_search"
	case "url_context_call":
		return HostedToolTypeFetch, "url_context"
	case "code_execution_call":
		return HostedToolTypeCodeRunner, "code_execution"
	default:
		return HostedToolType(stepType), stepType
	}
}

func mapGoogleInteractionHostedResultType(stepType string) (HostedToolType, string) {
	switch stepType {
	case "google_search_result":
		return HostedToolTypeWebSearch, "google_search"
	case "url_context_result":
		return HostedToolTypeFetch, "url_context"
	case "code_execution_result":
		return HostedToolTypeCodeRunner, "code_execution"
	default:
		return HostedToolType(stepType), stepType
	}
}

func decodeJSONObjectOrWrap(raw json.RawMessage) map[string]any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		return obj
	}
	var val any
	if err := json.Unmarshal(trimmed, &val); err == nil {
		return map[string]any{"value": val}
	}
	return map[string]any{"raw": string(trimmed)}
}
