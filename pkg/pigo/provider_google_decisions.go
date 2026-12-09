package pigo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode"
)

const (
	googleDecisionsDefaultModel   = "gemini-decision-1"
	googleDecisionsMaxQuestions   = 1000
	googleDecisionsMinOptions     = 2
	googleDecisionsMaxOptions     = 255
	googleDecisionsDefaultBaseURL = googleInteractionsDefaultBaseURL
)

// DecisionQuestionType identifies one Gemini Decisions API question/answer kind.
type DecisionQuestionType string

const (
	DecisionQuestionTypeNoul   DecisionQuestionType = "noul"
	DecisionQuestionTypeChoice DecisionQuestionType = "choice"
	DecisionQuestionTypeScore  DecisionQuestionType = "score"
)

// DecisionContent represents a single content block in a Decisions API shared
// input (text, image, audio, video, or document) or question instructions (text).
type DecisionContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	URI      string `json:"uri,omitempty"`
	MIMEType string `json:"mime_type,omitempty"`
}

func DecisionTextContent(text string) DecisionContent {
	return DecisionContent{Type: "text", Text: text}
}

func DecisionImageContent(mimeType, base64Data string) DecisionContent {
	return DecisionContent{Type: "image", MIMEType: mimeType, Data: base64Data}
}

func DecisionImageURIContent(mimeType, uri string) DecisionContent {
	return DecisionContent{Type: "image", MIMEType: mimeType, URI: uri}
}

func DecisionMediaContent(mediaType, mimeType, base64Data string) DecisionContent {
	return DecisionContent{Type: strings.ToLower(strings.TrimSpace(mediaType)), MIMEType: mimeType, Data: base64Data}
}

func DecisionMediaURIContent(mediaType, mimeType, uri string) DecisionContent {
	return DecisionContent{Type: strings.ToLower(strings.TrimSpace(mediaType)), MIMEType: mimeType, URI: uri}
}

// DecisionInputFromBlocks converts pi-go text and image content blocks into
// Decisions API multimodal input blocks.
func DecisionInputFromBlocks(blocks []ContentBlock) []DecisionContent {
	if len(blocks) == 0 {
		return nil
	}
	out := make([]DecisionContent, 0, len(blocks))
	for _, block := range blocks {
		switch typed := block.(type) {
		case TextContent:
			if strings.TrimSpace(typed.Text) != "" {
				out = append(out, DecisionTextContent(typed.Text))
			}
		case ImageContent:
			out = append(out, DecisionImageContent(typed.MIMEType, typed.Data))
		}
	}
	return out
}

// DecisionNoulCriteria defines optional true/false outcome descriptions for a
// binary yes/no (noul) decision question.
type DecisionNoulCriteria struct {
	TrueDescription  string `json:"true_description,omitempty"`
	FalseDescription string `json:"false_description,omitempty"`
}

// DecisionQuestion defines one binary (noul), categorical (choice), or rubric
// scale (score) question evaluated against a shared input.
type DecisionQuestion struct {
	Type              DecisionQuestionType
	Instructions      string
	InstructionBlocks []DecisionContent
	NoulCriteria      *DecisionNoulCriteria
	ChoiceCriteria    map[string]string
	ScoreCriteria     []string
}

func NewNoulQuestion(instructions string, criteria *DecisionNoulCriteria) DecisionQuestion {
	var copied *DecisionNoulCriteria
	if criteria != nil {
		c := *criteria
		copied = &c
	}
	return DecisionQuestion{
		Type:         DecisionQuestionTypeNoul,
		Instructions: instructions,
		NoulCriteria: copied,
	}
}

func NewChoiceQuestion(instructions string, criteria map[string]string) DecisionQuestion {
	copied := make(map[string]string, len(criteria))
	for k, v := range criteria {
		copied[k] = v
	}
	return DecisionQuestion{
		Type:           DecisionQuestionTypeChoice,
		Instructions:   instructions,
		ChoiceCriteria: copied,
	}
}

func NewScoreQuestion(instructions string, criteria []string) DecisionQuestion {
	return DecisionQuestion{
		Type:          DecisionQuestionTypeScore,
		Instructions:  instructions,
		ScoreCriteria: append([]string(nil), criteria...),
	}
}

// DecisionRequest evaluates 1..1000 structured decision questions against a
// shared input prefix (InputText or multimodal Input).
type DecisionRequest struct {
	Model     string
	InputText string
	Input     []DecisionContent
	Questions map[string]DecisionQuestion
}

// DecisionOptions configures transport, authentication, and hooks for a
// Gemini Decisions API call.
type DecisionOptions struct {
	BaseURL    string
	APIKey     string
	Auth       map[Provider]AuthConfig
	HTTPClient *http.Client
	Headers    map[string]string
	TimeoutMs  int
	OnPayload  func(payload any, model Model) any
	OnResponse func(response ProviderResponse, model Model)
}

// DecisionAnswer holds the calibrated probabilities returned for one question.
type DecisionAnswer struct {
	Type          DecisionQuestionType `json:"type"`
	Confidence    float64              `json:"confidence"`
	Noul          float64              `json:"noul,omitempty"`
	Choice        string               `json:"choice,omitempty"`
	Score         float64              `json:"score,omitempty"`
	Probabilities map[string]float64   `json:"probabilities,omitempty"`
	Legend        map[string]string    `json:"legend,omitempty"`
}

// Yes reports whether a noul answer meets or exceeds threshold (default 0.5
// when threshold <= 0).
func (a DecisionAnswer) Yes(threshold float64) bool {
	if a.Type != DecisionQuestionTypeNoul {
		return false
	}
	if threshold <= 0 {
		threshold = 0.5
	}
	return a.Noul >= threshold
}

// TopScoreLevel returns the highest-probability discrete level for a score
// answer along with its legend description and probability.
func (a DecisionAnswer) TopScoreLevel() (index string, description string, probability float64, ok bool) {
	if a.Type != DecisionQuestionTypeScore || len(a.Probabilities) == 0 {
		return "", "", 0, false
	}
	keys := make([]string, 0, len(a.Probabilities))
	for k := range a.Probabilities {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	bestKey := keys[0]
	bestProb := a.Probabilities[bestKey]
	for _, k := range keys[1:] {
		if p := a.Probabilities[k]; p > bestProb {
			bestKey = k
			bestProb = p
		}
	}
	return bestKey, a.Legend[bestKey], bestProb, true
}

// NormalizedScore scales a score answer into [0, 1] by dividing by the highest
// level index (len(Legend) - 1).
func (a DecisionAnswer) NormalizedScore() float64 {
	if a.Type != DecisionQuestionTypeScore || len(a.Legend) < 2 {
		return 0
	}
	return a.Score / float64(len(a.Legend)-1)
}

// DecisionPromptFeedback reports input content-filter blocking, if any.
type DecisionPromptFeedback struct {
	BlockReason        string `json:"block_reason,omitempty"`
	BlockReasonMessage string `json:"block_reason_message,omitempty"`
}

// DecisionModalityTokens reports input token breakdown for one modality.
type DecisionModalityTokens struct {
	Modality string `json:"modality"`
	Tokens   int    `json:"tokens"`
}

// DecisionResponse is the parsed result of a Gemini Decisions API call.
type DecisionResponse struct {
	Model                 string
	Answers               map[string]DecisionAnswer
	PromptFeedback        *DecisionPromptFeedback
	Usage                 Usage
	UsageReported         bool
	InputTokensByModality []DecisionModalityTokens
}

type googleDecisionWireRequest struct {
	Model     string                        `json:"model"`
	Input     any                           `json:"input"`
	Questions map[string]googleDecisionWire `json:"questions"`
}

type googleDecisionWire struct {
	Type         DecisionQuestionType `json:"type"`
	Instructions any                  `json:"instructions"`
	Criteria     any                  `json:"criteria,omitempty"`
}

type googleDecisionWireUsage struct {
	TotalInputTokens      int                      `json:"total_input_tokens,omitempty"`
	TotalCachedTokens     int                      `json:"total_cached_tokens,omitempty"`
	TotalOutputTokens     int                      `json:"total_output_tokens,omitempty"`
	TotalThoughtTokens    int                      `json:"total_thought_tokens,omitempty"`
	TotalTokens           int                      `json:"total_tokens,omitempty"`
	InputTokensByModality []DecisionModalityTokens `json:"input_tokens_by_modality,omitempty"`
}

type googleDecisionWireResponse struct {
	Answers        map[string]json.RawMessage `json:"answers,omitempty"`
	PromptFeedback *DecisionPromptFeedback    `json:"prompt_feedback,omitempty"`
	Usage          *googleDecisionWireUsage   `json:"usage,omitempty"`
}

// Validate checks request constraints locally before issuing an HTTP call.
func (r DecisionRequest) Validate() error {
	hasText := strings.TrimSpace(r.InputText) != ""
	hasBlocks := len(r.Input) > 0
	if !hasText && !hasBlocks {
		return errors.New("decision request requires non-empty input")
	}
	if hasText && hasBlocks {
		return errors.New("decision request must set either InputText or Input, not both")
	}
	for i, block := range r.Input {
		if err := validateDecisionContent(block, false); err != nil {
			return fmt.Errorf("decision input[%d]: %w", i, err)
		}
	}
	if len(r.Questions) == 0 {
		return errors.New("decision request requires at least one question")
	}
	if len(r.Questions) > googleDecisionsMaxQuestions {
		return fmt.Errorf("decision request exceeds maximum of %d questions", googleDecisionsMaxQuestions)
	}
	for id, q := range r.Questions {
		if strings.TrimSpace(id) == "" {
			return errors.New("decision question ID must not be empty")
		}
		if err := q.validate(); err != nil {
			return fmt.Errorf("decision question %q: %w", id, err)
		}
	}
	return nil
}

func (q DecisionQuestion) validate() error {
	hasText := strings.TrimSpace(q.Instructions) != ""
	hasBlocks := len(q.InstructionBlocks) > 0
	if !hasText && !hasBlocks {
		return errors.New("instructions are required")
	}
	if hasText && hasBlocks {
		return errors.New("set either Instructions or InstructionBlocks, not both")
	}
	for i, block := range q.InstructionBlocks {
		if err := validateDecisionContent(block, true); err != nil {
			return fmt.Errorf("instruction_blocks[%d]: %w", i, err)
		}
	}

	switch q.Type {
	case DecisionQuestionTypeNoul:
		return nil
	case DecisionQuestionTypeChoice:
		if len(q.ChoiceCriteria) < googleDecisionsMinOptions || len(q.ChoiceCriteria) > googleDecisionsMaxOptions {
			return fmt.Errorf("choice question requires between %d and %d options", googleDecisionsMinOptions, googleDecisionsMaxOptions)
		}
		for optionID := range q.ChoiceCriteria {
			if optionID == "" || strings.TrimSpace(optionID) != optionID {
				return fmt.Errorf("invalid choice option ID %q: must be non-empty without leading or trailing whitespace", optionID)
			}
			for _, r := range optionID {
				if unicode.IsControl(r) {
					return fmt.Errorf("invalid choice option ID %q: must not contain control characters", optionID)
				}
			}
		}
		return nil
	case DecisionQuestionTypeScore:
		if len(q.ScoreCriteria) < googleDecisionsMinOptions || len(q.ScoreCriteria) > googleDecisionsMaxOptions {
			return fmt.Errorf("score question requires between %d and %d levels", googleDecisionsMinOptions, googleDecisionsMaxOptions)
		}
		for i, level := range q.ScoreCriteria {
			if strings.TrimSpace(level) == "" {
				return fmt.Errorf("score level %d description must not be empty", i)
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported question type %q", q.Type)
	}
}

func validateDecisionContent(block DecisionContent, instructionsOnly bool) error {
	typ := strings.ToLower(strings.TrimSpace(block.Type))
	if instructionsOnly && typ != "text" {
		return fmt.Errorf("instructions only support text content, got %q", block.Type)
	}
	switch typ {
	case "text":
		if strings.TrimSpace(block.Text) == "" {
			return errors.New("text content must not be empty")
		}
		return nil
	case "image", "audio", "video", "document":
		if strings.TrimSpace(block.Data) == "" && strings.TrimSpace(block.URI) == "" {
			return fmt.Errorf("%s content requires data or uri", typ)
		}
		return nil
	default:
		return fmt.Errorf("unsupported content type %q", block.Type)
	}
}

func buildGoogleDecisionWireRequest(model Model, req DecisionRequest) (googleDecisionWireRequest, error) {
	if err := req.Validate(); err != nil {
		return googleDecisionWireRequest{}, err
	}
	modelID := strings.TrimSpace(req.Model)
	if modelID == "" {
		modelID = strings.TrimSpace(model.ID)
	}
	if modelID == "" {
		modelID = googleDecisionsDefaultModel
	}

	var input any
	if strings.TrimSpace(req.InputText) != "" {
		input = req.InputText
	} else {
		copied := make([]DecisionContent, len(req.Input))
		for i, block := range req.Input {
			block.Type = strings.ToLower(strings.TrimSpace(block.Type))
			copied[i] = block
		}
		input = copied
	}

	questions := make(map[string]googleDecisionWire, len(req.Questions))
	for id, q := range req.Questions {
		var instructions any
		if strings.TrimSpace(q.Instructions) != "" {
			instructions = q.Instructions
		} else {
			blocks := make([]DecisionContent, len(q.InstructionBlocks))
			for i, b := range q.InstructionBlocks {
				b.Type = "text"
				blocks[i] = b
			}
			instructions = blocks
		}

		wire := googleDecisionWire{
			Type:         q.Type,
			Instructions: instructions,
		}
		switch q.Type {
		case DecisionQuestionTypeNoul:
			if q.NoulCriteria != nil && (strings.TrimSpace(q.NoulCriteria.TrueDescription) != "" || strings.TrimSpace(q.NoulCriteria.FalseDescription) != "") {
				wire.Criteria = q.NoulCriteria
			}
		case DecisionQuestionTypeChoice:
			criteria := make(map[string]string, len(q.ChoiceCriteria))
			for k, v := range q.ChoiceCriteria {
				criteria[k] = v
			}
			wire.Criteria = criteria
		case DecisionQuestionTypeScore:
			wire.Criteria = append([]string(nil), q.ScoreCriteria...)
		}
		questions[id] = wire
	}

	return googleDecisionWireRequest{
		Model:     modelID,
		Input:     input,
		Questions: questions,
	}, nil
}

// resolveGoogleDecisionsURL joins /decisions onto the base URL while preserving
// query parameters and fragments component-wise.
func resolveGoogleDecisionsURL(base string) (string, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		base = googleDecisionsDefaultBaseURL
	}
	legacy := strings.TrimRight(base, "/")
	if !strings.HasSuffix(legacy, "/decisions") {
		legacy += "/decisions"
	}
	if !strings.ContainsAny(base, "?#") {
		return legacy, nil
	}
	u, err := url.Parse(base)
	if err != nil || u.Opaque != "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return legacy, nil
	}
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return "", withProviderFailure(fmt.Errorf("Google Decisions URL has an invalid query"), ProviderFailureSDK, "invalid_stream_query")
	}
	escaped := strings.TrimRight(u.EscapedPath(), "/")
	if !strings.HasSuffix(escaped, "/decisions") {
		escaped += "/decisions"
	}
	path, err := url.PathUnescape(escaped)
	if err != nil {
		return legacy, nil
	}
	u.Path, u.RawPath = path, escaped
	return u.String(), nil
}

// CreateDecision evaluates calibrated decision questions using Gemini Decision 1
// (or req.Model if specified) through POST /v1beta/decisions.
func CreateDecision(ctx context.Context, req DecisionRequest, opts DecisionOptions) (*DecisionResponse, error) {
	modelID := strings.TrimSpace(req.Model)
	if modelID == "" {
		modelID = googleDecisionsDefaultModel
	}
	var model Model
	if builtIn := GetModel("google", modelID); builtIn != nil {
		model = *builtIn
	} else {
		model = Model{
			ID:            modelID,
			Name:          modelID,
			API:           "google-decisions",
			Provider:      "google",
			BaseURL:       googleDecisionsDefaultBaseURL,
			Input:         []InputType{InputText, InputImage},
			Cost:          UsageCost{Input: 0.1},
			ContextWindow: 262144,
		}
	}
	return CreateDecisionWithModel(ctx, model, req, opts)
}

// CreateDecisionWithModel evaluates calibrated decision questions using the
// provided model metadata (BaseURL, Provider, Cost, Headers).
// If the provider reports usage but its answers cannot be decoded, the
// returned response contains that usage alongside the error.
func CreateDecisionWithModel(ctx context.Context, model Model, req DecisionRequest, opts DecisionOptions) (*DecisionResponse, error) {
	if model.Provider == "" {
		model.Provider = "google"
	}
	if model.API == "" {
		model.API = "google-decisions"
	}
	if strings.TrimSpace(opts.BaseURL) != "" {
		model.BaseURL = strings.TrimSpace(opts.BaseURL)
	}
	if strings.TrimSpace(model.BaseURL) == "" {
		model.BaseURL = googleDecisionsDefaultBaseURL
	}

	wireReq, err := buildGoogleDecisionWireRequest(model, req)
	if err != nil {
		return nil, err
	}
	payload := any(wireReq)
	if opts.OnPayload != nil {
		if next := opts.OnPayload(payload, model); next != nil {
			payload = next
		}
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	endpoint, err := resolveGoogleDecisionsURL(model.BaseURL)
	if err != nil {
		return nil, err
	}

	apiKey := opts.APIKey
	if apiKey == "" {
		apiKey = ResolveAPIKey(model.Provider, opts.Auth)
	}
	if apiKey == "" {
		apiKey = GetEnvAPIKey(model.Provider)
	}
	if apiKey == "" {
		return nil, errors.New("missing api key")
	}

	requestCtx, cancel := providerRequestContext(ctx, opts.TimeoutMs)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("x-goog-api-key", apiKey)
	httpReq.Header.Set("Api-Revision", googleInteractionsAPIRevision)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	for key, value := range mergeRequestHeaders(model.Headers, opts.Headers) {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
			continue
		}
		httpReq.Header.Set(key, value)
	}

	client := providerHTTPClient(opts.HTTPClient)
	httpRes, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = httpRes.Body.Close()
	}()

	if opts.OnResponse != nil {
		opts.OnResponse(ProviderResponse{Status: httpRes.StatusCode, Headers: cloneGoogleHTTPHeaders(httpRes.Header)}, model)
	}
	if httpRes.StatusCode < 200 || httpRes.StatusCode >= 300 {
		body, readErr := io.ReadAll(httpRes.Body)
		failure := fmt.Errorf("google decisions upstream returned status %d: %s", httpRes.StatusCode, parseGoogleErrorMessage(body))
		if readErr != nil {
			failure = fmt.Errorf("%v: %w", failure, readErr)
		}
		return nil, withProviderHTTPStatus(failure, httpRes.StatusCode)
	}

	rawBody, err := io.ReadAll(httpRes.Body)
	if err != nil {
		return nil, err
	}

	var wireRes googleDecisionWireResponse
	if err := json.Unmarshal(rawBody, &wireRes); err != nil {
		return nil, withProviderFailure(fmt.Errorf("decode google decisions response: %w", err), ProviderFailureParse, "invalid_json")
	}

	result := &DecisionResponse{
		Model:          wireReq.Model,
		PromptFeedback: wireRes.PromptFeedback,
	}
	if wireRes.Usage != nil {
		if err := applyGoogleDecisionUsage(result, model, *wireRes.Usage); err != nil {
			return nil, err
		}
	}
	if wireRes.PromptFeedback != nil && strings.TrimSpace(wireRes.PromptFeedback.BlockReason) != "" {
		return result, nil
	}
	answers := make(map[string]DecisionAnswer, len(wireRes.Answers))
	for id, raw := range wireRes.Answers {
		question, ok := req.Questions[id]
		if !ok {
			return result, withProviderFailure(fmt.Errorf("google-decisions: answer to unknown question %q", id), ProviderFailureParse, "invalid_answer")
		}
		answer, err := decodeGoogleDecisionAnswer(raw, question)
		if err != nil {
			return result, withProviderFailure(fmt.Errorf("google-decisions: answer %q: %w", id, err), ProviderFailureParse, "invalid_answer")
		}
		answers[id] = answer
	}
	result.Answers = answers
	return result, nil
}

func decodeGoogleDecisionAnswer(raw json.RawMessage, question DecisionQuestion) (DecisionAnswer, error) {
	// A missing or null scalar must not turn into a valid zero-valued answer.
	var wire struct {
		DecisionAnswer
		Noul  *float64 `json:"noul"`
		Score *float64 `json:"score"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return DecisionAnswer{}, err
	}
	if wire.Type != question.Type {
		return DecisionAnswer{}, fmt.Errorf("expected type %q, got %q", question.Type, wire.Type)
	}
	answer := wire.DecisionAnswer
	switch question.Type {
	case DecisionQuestionTypeNoul:
		if wire.Noul == nil || *wire.Noul < 0 || *wire.Noul > 1 {
			return DecisionAnswer{}, errors.New("noul probability must be a number between 0 and 1")
		}
		answer.Noul = *wire.Noul
	case DecisionQuestionTypeChoice:
		if _, ok := question.ChoiceCriteria[answer.Choice]; !ok {
			return DecisionAnswer{}, fmt.Errorf("unknown choice %q", answer.Choice)
		}
	case DecisionQuestionTypeScore:
		if wire.Score == nil || *wire.Score < 0 || *wire.Score > float64(len(question.ScoreCriteria)-1) {
			return DecisionAnswer{}, errors.New("score must be a number within the rubric range")
		}
		answer.Score = *wire.Score
	}
	return answer, nil
}

func applyGoogleDecisionUsage(result *DecisionResponse, model Model, usage googleDecisionWireUsage) error {
	for _, count := range []int{usage.TotalInputTokens, usage.TotalCachedTokens, usage.TotalOutputTokens, usage.TotalThoughtTokens, usage.TotalTokens} {
		if count < 0 {
			return withProviderFailure(fmt.Errorf("Google Decisions usage contains a negative token count"), ProviderFailureParse, "invalid_usage")
		}
	}
	if usage.TotalCachedTokens > usage.TotalInputTokens || usage.TotalOutputTokens > math.MaxInt-usage.TotalThoughtTokens {
		return withProviderFailure(fmt.Errorf("Google Decisions usage token counts cannot be represented"), ProviderFailureParse, "invalid_usage")
	}
	totalTokens := usage.TotalTokens
	if totalTokens == 0 {
		outSum := usage.TotalOutputTokens + usage.TotalThoughtTokens
		if usage.TotalInputTokens <= math.MaxInt-outSum {
			totalTokens = usage.TotalInputTokens + outSum
		}
	}
	result.Usage = Usage{
		Input:       usage.TotalInputTokens - usage.TotalCachedTokens,
		Output:      usage.TotalOutputTokens + usage.TotalThoughtTokens,
		CacheRead:   usage.TotalCachedTokens,
		TotalTokens: totalTokens,
	}
	result.Usage.Cost = CalculateCost(model, result.Usage)
	result.UsageReported = true
	if len(usage.InputTokensByModality) > 0 {
		result.InputTokensByModality = append([]DecisionModalityTokens(nil), usage.InputTokensByModality...)
	}
	return nil
}
