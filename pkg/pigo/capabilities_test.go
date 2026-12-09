package pigo

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func TestLookupModelCapabilitiesUsesStaticRegistryFacts(t *testing.T) {
	snapshot, ok := LookupModelCapabilities("openai", "gpt-5.4")
	if !ok {
		t.Fatal("expected registered OpenAI model capability snapshot")
	}
	if snapshot.Provider != "openai" || snapshot.ModelID != "gpt-5.4" || snapshot.WireAPI != "openai-responses" || snapshot.BaseURL != "https://api.openai.com" {
		t.Fatalf("unexpected identity: %+v", snapshot)
	}
	if !slices.Equal(snapshot.Input, []InputType{InputText, InputImage}) || snapshot.ContextWindow != 272_000 || snapshot.MaxOutputTokens != 128_000 {
		t.Fatalf("unexpected model limits/input: %+v", snapshot)
	}
	assertCapability(t, "streaming", snapshot.Capabilities.Streaming, CapabilitySupported)
	assertCapability(t, "tools", snapshot.Capabilities.Tools, CapabilitySupported)
	assertCapability(t, "strict tools", snapshot.Capabilities.StrictTools, CapabilityUnsupported)
	assertCapability(t, "tool choice", snapshot.Capabilities.ToolChoice, CapabilitySupported)
	assertCapability(t, "temperature", snapshot.Capabilities.Temperature, CapabilitySupported)
	assertCapability(t, "top_p", snapshot.Capabilities.TopP, CapabilitySupported)
	assertCapability(t, "parallel tool calls", snapshot.Capabilities.ParallelToolCalls, CapabilitySupported)
	assertCapability(t, "reasoning", snapshot.Capabilities.Reasoning, CapabilitySupported)
	assertCapability(t, "reasoning levels", snapshot.Capabilities.ReasoningLevels, CapabilitySupported)
	if snapshot.Capabilities.DefaultReasoningLevel != ModelThinkingLevelOff ||
		!slices.Equal(snapshot.Capabilities.SupportedReasoningLevels, []ModelThinkingLevel{
			ModelThinkingLevelOff,
			ModelThinkingLevelLow,
			ModelThinkingLevelMedium,
			ModelThinkingLevelHigh,
			ModelThinkingLevelXHigh,
		}) ||
		!slices.Equal(snapshot.Capabilities.TemperatureReasoningLevels, []ModelThinkingLevel{ModelThinkingLevelOff}) ||
		!slices.Equal(snapshot.Capabilities.TopPReasoningLevels, []ModelThinkingLevel{ModelThinkingLevelOff}) {
		t.Fatalf("unexpected GPT-5.4 reasoning and sampling constraints: %+v", snapshot.Capabilities)
	}
	assertCapability(t, "json_object", snapshot.ResponseFormats.JSONObject, CapabilitySupported)
	assertCapability(t, "json_schema", snapshot.ResponseFormats.JSONSchema, CapabilitySupported)

	kimi, ok := LookupModelCapabilities("kimi-coding", "k2p5")
	if !ok {
		t.Fatal("expected registered Kimi model capability snapshot")
	}
	assertCapability(t, "Kimi tools", kimi.Capabilities.Tools, CapabilitySupported)
	assertCapability(t, "Kimi tool choice", kimi.Capabilities.ToolChoice, CapabilityUnsupported)
	if !slices.Equal(kimi.HostedTools, []HostedToolType{
		HostedToolTypeWebSearch,
		HostedToolTypeFetch,
		HostedToolTypeCodeRunner,
		HostedToolTypeExcel,
	}) {
		t.Fatalf("unexpected Kimi hosted tools: %+v", kimi.HostedTools)
	}
}

func TestLookupModelCapabilitiesDistinguishesWireAPIsAndExplicitReasoningLevels(t *testing.T) {
	luna, ok := LookupModelCapabilities("opencode-go", "gpt-5.6-luna")
	if !ok {
		t.Fatal("expected OpenCode Go Luna capability snapshot")
	}
	deepSeek, ok := LookupModelCapabilities("opencode-go", "deepseek-v4-flash")
	if !ok {
		t.Fatal("expected OpenCode Go DeepSeek capability snapshot")
	}
	miniMax, ok := LookupModelCapabilities("opencode-go", "minimax-m2.7")
	if !ok {
		t.Fatal("expected OpenCode Go MiniMax capability snapshot")
	}

	if luna.WireAPI != "openai-responses" || deepSeek.WireAPI != "openai-completions" || miniMax.WireAPI != "openai-completions" {
		t.Fatalf("unexpected wire APIs: luna=%q deepseek=%q minimax=%q", luna.WireAPI, deepSeek.WireAPI, miniMax.WireAPI)
	}
	if luna.ResponseFormats.JSONObject != CapabilitySupported || luna.ResponseFormats.JSONSchema != CapabilitySupported {
		t.Fatalf("expected Luna model-scoped structured output facts: %+v", luna.ResponseFormats)
	}
	assertCapability(t, "Luna top_p", luna.Capabilities.TopP, CapabilityUnknown)
	assertCapability(t, "Luna parallel tool calls", luna.Capabilities.ParallelToolCalls, CapabilitySupported)
	if deepSeek.ResponseFormats.JSONObject != CapabilityUnsupported || deepSeek.ResponseFormats.JSONSchema != CapabilityUnsupported {
		t.Fatalf("expected Completions response formats to fail closed: %+v", deepSeek.ResponseFormats)
	}
	if miniMax.Capabilities.Temperature != CapabilityUnknown {
		t.Fatalf("expected conditional MiniMax temperature support to remain unknown, got %q", miniMax.Capabilities.Temperature)
	}

	wantLunaLevels := []ModelThinkingLevel{
		ModelThinkingLevelOff,
		ModelThinkingLevelLow,
		ModelThinkingLevelMedium,
		ModelThinkingLevelHigh,
		ModelThinkingLevelXHigh,
		ModelThinkingLevelMax,
	}
	if luna.Capabilities.ReasoningLevels != CapabilitySupported || !slices.Equal(luna.Capabilities.SupportedReasoningLevels, wantLunaLevels) {
		t.Fatalf("unexpected Luna reasoning levels: %+v", luna.Capabilities)
	}
	wantDeepSeekLevels := []ModelThinkingLevel{
		ModelThinkingLevelLow,
		ModelThinkingLevelHigh,
		ModelThinkingLevelMax,
	}
	if deepSeek.Capabilities.ReasoningLevels != CapabilitySupported || !slices.Equal(deepSeek.Capabilities.SupportedReasoningLevels, wantDeepSeekLevels) {
		t.Fatalf("unexpected DeepSeek reasoning levels: %+v", deepSeek.Capabilities)
	}
}

func TestCapabilitySnapshotsIncludeExactDispatchEndpoints(t *testing.T) {
	tests := []struct {
		provider Provider
		modelID  string
		wantURL  string
	}{
		{provider: "openai", modelID: "gpt-5.6-sol", wantURL: "https://api.openai.com"},
		{provider: "deepseek", modelID: "deepseek-flash", wantURL: "https://api.deepseek.com"},
		{provider: "opencode-go", modelID: "gpt-5.6-luna", wantURL: openCodeGoBaseURL},
	}

	for _, test := range tests {
		t.Run(string(test.provider)+"/"+test.modelID, func(t *testing.T) {
			snapshot, ok := LookupModelCapabilities(test.provider, test.modelID)
			if !ok {
				t.Fatalf("expected exact capability snapshot for %q/%q", test.provider, test.modelID)
			}
			if snapshot.BaseURL != test.wantURL {
				t.Fatalf("base URL = %q, want %q", snapshot.BaseURL, test.wantURL)
			}
		})
	}
}

func TestOpenAIGPT56CatalogUsesUpstreamDefaultCapabilityFacts(t *testing.T) {
	wantLevels := []ModelThinkingLevel{
		ModelThinkingLevelOff,
		ModelThinkingLevelLow,
		ModelThinkingLevelMedium,
		ModelThinkingLevelHigh,
		ModelThinkingLevelXHigh,
		ModelThinkingLevelMax,
	}
	for _, modelID := range []string{"gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna"} {
		t.Run(modelID, func(t *testing.T) {
			snapshot, ok := LookupModelCapabilities("openai", modelID)
			if !ok {
				t.Fatalf("expected exact OpenAI capability lookup for %q", modelID)
			}
			if snapshot.Provider != "openai" || snapshot.ModelID != modelID || snapshot.WireAPI != "openai-responses" || snapshot.BaseURL != "https://api.openai.com" {
				t.Fatalf("unexpected identity for %q: %+v", modelID, snapshot)
			}
			// Upstream caps default native models at the short-context price tier.
			if snapshot.ContextWindow != 272_000 || snapshot.MaxOutputTokens != 128_000 || !slices.Equal(snapshot.Input, []InputType{InputText, InputImage}) {
				t.Fatalf("unexpected default limits or input modes for %q: %+v", modelID, snapshot)
			}
			assertCapability(t, "streaming", snapshot.Capabilities.Streaming, CapabilitySupported)
			assertCapability(t, "function calling", snapshot.Capabilities.Tools, CapabilitySupported)
			assertCapability(t, "top_p", snapshot.Capabilities.TopP, CapabilitySupported)
			assertCapability(t, "parallel tool calls", snapshot.Capabilities.ParallelToolCalls, CapabilitySupported)
			assertCapability(t, "reasoning", snapshot.Capabilities.Reasoning, CapabilitySupported)
			assertCapability(t, "reasoning levels", snapshot.Capabilities.ReasoningLevels, CapabilitySupported)
			if snapshot.Capabilities.DefaultReasoningLevel != ModelThinkingLevelMedium ||
				!slices.Equal(snapshot.Capabilities.SupportedReasoningLevels, wantLevels) ||
				!slices.Equal(snapshot.Capabilities.TemperatureReasoningLevels, wantLevels) ||
				!slices.Equal(snapshot.Capabilities.TopPReasoningLevels, wantLevels) {
				t.Fatalf("unexpected reasoning or sampling levels for %q: %+v", modelID, snapshot.Capabilities)
			}
			assertCapability(t, "json_object", snapshot.ResponseFormats.JSONObject, CapabilitySupported)
			assertCapability(t, "json_schema", snapshot.ResponseFormats.JSONSchema, CapabilitySupported)

			model := GetModel("openai", modelID)
			if model == nil || model.ThinkingLevelMap[ModelThinkingLevelMinimal] != "" || model.ThinkingLevelMap[ModelThinkingLevelOff] != "none" {
				t.Fatalf("unexpected GPT-5.6 runtime reasoning map for %q: %+v", modelID, model)
			}
		})
	}
}

func TestOpenAIResponsesSamplingConstraintsAreExactPerModel(t *testing.T) {
	for _, modelID := range []string{"gpt-5.1", "gpt-5.2", "gpt-5.4"} {
		t.Run(modelID, func(t *testing.T) {
			snapshot, ok := LookupModelCapabilities("openai", modelID)
			if !ok {
				t.Fatalf("expected exact OpenAI capability lookup for %q", modelID)
			}
			assertCapability(t, "temperature", snapshot.Capabilities.Temperature, CapabilitySupported)
			assertCapability(t, "top_p", snapshot.Capabilities.TopP, CapabilitySupported)
			if snapshot.Capabilities.DefaultReasoningLevel != ModelThinkingLevelOff ||
				!slices.Equal(snapshot.Capabilities.TemperatureReasoningLevels, []ModelThinkingLevel{ModelThinkingLevelOff}) ||
				!slices.Equal(snapshot.Capabilities.TopPReasoningLevels, []ModelThinkingLevel{ModelThinkingLevelOff}) {
				t.Fatalf("unexpected sampling constraints for %q: %+v", modelID, snapshot.Capabilities)
			}
		})
	}

	mini, ok := LookupModelCapabilities("openai", "gpt-5.4-mini")
	if !ok {
		t.Fatal("expected exact OpenAI GPT-5.4 Mini capability lookup")
	}
	assertCapability(t, "GPT-5.4 Mini temperature", mini.Capabilities.Temperature, CapabilityUnknown)
	assertCapability(t, "GPT-5.4 Mini top_p", mini.Capabilities.TopP, CapabilityUnknown)
	if len(mini.Capabilities.TemperatureReasoningLevels) != 0 || len(mini.Capabilities.TopPReasoningLevels) != 0 {
		t.Fatalf("GPT-5.4 Mini must not invent sampling constraints: %+v", mini.Capabilities)
	}
}

func TestOpenAIResponsesKeepsSamplingModelScoped(t *testing.T) {
	tests := []struct {
		api          API
		wantTemp     CapabilitySupport
		wantTopP     CapabilitySupport
		wantParallel CapabilitySupport
	}{
		{api: "openai-responses", wantTemp: CapabilityUnknown, wantTopP: CapabilityUnknown, wantParallel: CapabilitySupported},
		{api: "openai-codex-responses", wantTemp: CapabilitySupported, wantTopP: CapabilityUnsupported, wantParallel: CapabilityUnsupported},
		{api: "openai-completions", wantTemp: CapabilitySupported, wantTopP: CapabilityUnsupported, wantParallel: CapabilityUnsupported},
		{api: "anthropic-messages", wantTemp: CapabilityUnknown, wantTopP: CapabilityUnsupported, wantParallel: CapabilityUnsupported},
		{api: "commandcode-custom", wantTemp: CapabilityUnknown, wantTopP: CapabilityUnsupported, wantParallel: CapabilityUnsupported},
		{api: "deepseek-chat-completions", wantTemp: CapabilitySupported, wantTopP: CapabilityUnsupported, wantParallel: CapabilityUnsupported},
		{api: "google-decisions", wantTemp: CapabilityUnsupported, wantTopP: CapabilityUnsupported, wantParallel: CapabilityUnsupported},
		{api: "google-generative-ai", wantTemp: CapabilitySupported, wantTopP: CapabilityUnsupported, wantParallel: CapabilityUnsupported},
		{api: "google-interactions", wantTemp: CapabilitySupported, wantTopP: CapabilitySupported, wantParallel: CapabilityUnsupported},
		{api: "mistral-conversations", wantTemp: CapabilitySupported, wantTopP: CapabilityUnsupported, wantParallel: CapabilityUnsupported},
	}

	for _, test := range tests {
		t.Run(string(test.api), func(t *testing.T) {
			module := GetAPIModule(test.api)
			if module == nil {
				t.Fatalf("expected registered API module %q", test.api)
			}
			assertCapability(t, "temperature", module.Capabilities.Temperature, test.wantTemp)
			assertCapability(t, "top_p", module.Capabilities.TopP, test.wantTopP)
			assertCapability(t, "parallel tool calls", module.Capabilities.ParallelToolCalls, test.wantParallel)
		})
	}
}

func TestOpenAIGPT56ReasoningPayloadMatchesCapabilitySnapshot(t *testing.T) {
	tests := []struct {
		requested  ModelThinkingLevel
		wantEffort string
		wantLevel  ModelThinkingLevel
		advertised bool
	}{
		{requested: ModelThinkingLevelOff, wantEffort: "none", wantLevel: ModelThinkingLevelOff, advertised: true},
		{requested: ModelThinkingLevelMinimal, wantEffort: "low", wantLevel: ModelThinkingLevelLow, advertised: false},
		{requested: ModelThinkingLevelMax, wantEffort: "max", wantLevel: ModelThinkingLevelMax, advertised: true},
	}

	for _, modelID := range []string{"gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna"} {
		t.Run(modelID, func(t *testing.T) {
			model := GetModel("openai", modelID)
			if model == nil {
				t.Fatalf("expected exact OpenAI model %q", modelID)
			}
			snapshot, ok := LookupModelCapabilities("openai", modelID)
			if !ok {
				t.Fatalf("expected exact capability snapshot for %q", modelID)
			}

			for _, test := range tests {
				t.Run(string(test.requested), func(t *testing.T) {
					request := mustBuildOpenAIResponsesRequest(t, nil, *model, Context{}, ProviderStreamOptions{
						Reasoning: ThinkingLevel(test.requested),
					})
					if request.Reasoning == nil || request.Reasoning.Effort != test.wantEffort {
						t.Fatalf("reasoning effort for %q = %+v, want %q", test.requested, request.Reasoning, test.wantEffort)
					}

					advertised := slices.Contains(snapshot.Capabilities.SupportedReasoningLevels, test.requested)
					if advertised != test.advertised {
						t.Fatalf("snapshot advertised %q = %t, want %t", test.requested, advertised, test.advertised)
					}
					if !slices.Contains(snapshot.Capabilities.SupportedReasoningLevels, test.wantLevel) {
						t.Fatalf("payload effort %q is absent from snapshot levels %+v", request.Reasoning.Effort, snapshot.Capabilities.SupportedReasoningLevels)
					}
				})
			}
		})
	}
}

func TestDynamicCommandCodeCapabilitiesRemainUnknownWhenDiscoveryOmitsFacts(t *testing.T) {
	isolateProviderRegistry(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"live-only","name":"Live Only","context_length":100000}]}`))
	}))
	defer server.Close()
	t.Setenv("COMMANDCODE_MODELS_URL", server.URL)
	t.Setenv("COMMANDCODE_MODELS_CACHE", filepath.Join(t.TempDir(), "commandcode-models.json"))

	if _, err := RefreshCommandCodeModelsWithResult(context.Background(), server.Client()); err != nil {
		t.Fatalf("refresh Command Code models: %v", err)
	}
	snapshot, ok := LookupModelCapabilities("commandcode", "live-only")
	if !ok {
		t.Fatal("expected dynamically discovered model capability snapshot")
	}
	if snapshot.WireAPI != "commandcode-custom" {
		t.Fatalf("wire API = %q", snapshot.WireAPI)
	}
	assertCapability(t, "streaming", snapshot.Capabilities.Streaming, CapabilitySupported)
	assertCapability(t, "tools", snapshot.Capabilities.Tools, CapabilityUnknown)
	assertCapability(t, "reasoning", snapshot.Capabilities.Reasoning, CapabilityUnknown)
	assertCapability(t, "reasoning levels", snapshot.Capabilities.ReasoningLevels, CapabilityUnknown)
	assertCapability(t, "temperature", snapshot.Capabilities.Temperature, CapabilityUnknown)
	assertCapability(t, "top_p", snapshot.Capabilities.TopP, CapabilityUnsupported)
	assertCapability(t, "parallel tool calls", snapshot.Capabilities.ParallelToolCalls, CapabilityUnsupported)
	if len(snapshot.Capabilities.SupportedReasoningLevels) != 0 {
		t.Fatalf("dynamic catalog must not invent reasoning levels: %+v", snapshot.Capabilities.SupportedReasoningLevels)
	}

	providerSnapshot, ok := SnapshotProviderModelCapabilities("commandcode")
	if !ok || len(providerSnapshot.Models) != 1 || providerSnapshot.Models[0].ModelID != "live-only" {
		t.Fatalf("unexpected provider snapshot: %+v", providerSnapshot)
	}
	if _, ok := LookupModelCapabilities("commandcode", "gpt-5.4"); ok {
		t.Fatal("replaced static catalog model must not remain queryable")
	}
}

func TestLookupModelCapabilitiesFailsClosedWithoutRegisteredFacts(t *testing.T) {
	isolateProviderRegistry(t)
	isolateAPIRegistry(t)

	if _, ok := LookupModelCapabilities("missing-provider", "missing-model"); ok {
		t.Fatal("unknown provider/model pair must not resolve")
	}

	provider := Provider("test-capability-provider")
	modelID := "gpt-5.6-name-must-not-infer"
	RegisterProviderModule(ProviderModule{
		Provider: provider,
		Capabilities: ProviderCapabilities{
			SupportsJSONOutput: true,
			SupportsJSONSchema: true,
		},
		Models: map[string]Model{
			modelID: {
				API:       "missing-wire-api",
				Reasoning: true,
				Capabilities: ModelCapabilities{
					Reasoning: CapabilityUnknown,
				},
			},
		},
	})

	snapshot, ok := LookupModelCapabilities(provider, modelID)
	if !ok {
		t.Fatal("registered model should resolve even when its wire API is unavailable")
	}
	assertCapability(t, "streaming", snapshot.Capabilities.Streaming, CapabilityUnsupported)
	assertCapability(t, "tools", snapshot.Capabilities.Tools, CapabilityUnsupported)
	assertCapability(t, "reasoning", snapshot.Capabilities.Reasoning, CapabilityUnsupported)
	assertCapability(t, "temperature", snapshot.Capabilities.Temperature, CapabilityUnsupported)
	assertCapability(t, "json_object", snapshot.ResponseFormats.JSONObject, CapabilityUnsupported)
	assertCapability(t, "json_schema", snapshot.ResponseFormats.JSONSchema, CapabilityUnsupported)
}

func TestLookupModelCapabilitiesMergesAPIProviderAndModelFacts(t *testing.T) {
	isolateProviderRegistry(t)
	isolateAPIRegistry(t)

	api := API("test-layered-capability-api")
	provider := Provider("test-layered-capability-provider")
	modelID := "gpt-5.6-name-must-not-infer"
	RegisterAPIModule(APIModule{
		API: api,
		Stream: func(Model, Context, ProviderStreamOptions) *AssistantMessageEventStream {
			return nil
		},
		Capabilities: ModelCapabilities{
			Tools:       CapabilitySupported,
			Temperature: CapabilitySupported,
		},
	})
	RegisterProviderModule(ProviderModule{
		Provider: provider,
		ModelCapabilities: ModelCapabilities{
			Temperature: CapabilityUnsupported,
		},
		Models: map[string]Model{
			modelID: {
				API:       api,
				Reasoning: true,
				Capabilities: ModelCapabilities{
					Tools:     CapabilityUnknown,
					Reasoning: CapabilityUnknown,
				},
			},
		},
	})

	snapshot, ok := LookupModelCapabilities(provider, modelID)
	if !ok {
		t.Fatal("expected layered capability snapshot")
	}
	assertCapability(t, "streaming", snapshot.Capabilities.Streaming, CapabilitySupported)
	assertCapability(t, "model tools override", snapshot.Capabilities.Tools, CapabilityUnknown)
	assertCapability(t, "provider temperature override", snapshot.Capabilities.Temperature, CapabilityUnsupported)
	assertCapability(t, "model reasoning override", snapshot.Capabilities.Reasoning, CapabilityUnknown)
	assertCapability(t, "unspecified top_p", snapshot.Capabilities.TopP, CapabilityUnknown)
}

func TestGetAPIModuleDoesNotExposeCapabilityMetadata(t *testing.T) {
	isolateAPIRegistry(t)

	api := API("test-cloned-capability-api")
	RegisterAPIModule(APIModule{
		API: api,
		Capabilities: ModelCapabilities{
			ReasoningLevels:            CapabilitySupported,
			SupportedReasoningLevels:   []ModelThinkingLevel{ModelThinkingLevelLow},
			TemperatureReasoningLevels: []ModelThinkingLevel{ModelThinkingLevelOff},
			TopPReasoningLevels:        []ModelThinkingLevel{ModelThinkingLevelOff},
		},
	})

	module := GetAPIModule(api)
	if module == nil {
		t.Fatal("expected registered API module")
	}
	module.Capabilities.SupportedReasoningLevels[0] = ModelThinkingLevelMax
	module.Capabilities.TemperatureReasoningLevels[0] = ModelThinkingLevelMax
	module.Capabilities.TopPReasoningLevels[0] = ModelThinkingLevelMax

	again := GetAPIModule(api)
	if again == nil ||
		!slices.Equal(again.Capabilities.SupportedReasoningLevels, []ModelThinkingLevel{ModelThinkingLevelLow}) ||
		!slices.Equal(again.Capabilities.TemperatureReasoningLevels, []ModelThinkingLevel{ModelThinkingLevelOff}) ||
		!slices.Equal(again.Capabilities.TopPReasoningLevels, []ModelThinkingLevel{ModelThinkingLevelOff}) {
		t.Fatalf("API module capability mutation leaked into registry: %+v", again)
	}
}

func TestCapabilitySnapshotsAreDeepCopiedAndSorted(t *testing.T) {
	providerSnapshot, ok := SnapshotProviderModelCapabilities("opencode-go")
	if !ok || len(providerSnapshot.Models) < 2 {
		t.Fatalf("unexpected OpenCode Go snapshot: %+v", providerSnapshot)
	}
	if !slices.IsSortedFunc(providerSnapshot.Models, func(left, right ModelCapabilitySnapshot) int {
		if left.ModelID < right.ModelID {
			return -1
		}
		if left.ModelID > right.ModelID {
			return 1
		}
		return 0
	}) {
		t.Fatal("provider snapshot models must be sorted")
	}

	var luna *ModelCapabilitySnapshot
	for index := range providerSnapshot.Models {
		if providerSnapshot.Models[index].ModelID == "gpt-5.6-luna" {
			luna = &providerSnapshot.Models[index]
			break
		}
	}
	if luna == nil || len(luna.Input) == 0 || len(luna.Capabilities.SupportedReasoningLevels) == 0 {
		t.Fatalf("expected mutable snapshot copies for Luna: %+v", luna)
	}
	luna.Input[0] = "mutated"
	luna.Capabilities.SupportedReasoningLevels[0] = "mutated"
	luna.BaseURL = "https://mutated.invalid"

	again, ok := LookupModelCapabilities("opencode-go", "gpt-5.6-luna")
	if !ok {
		t.Fatal("expected Luna lookup after snapshot mutation")
	}
	if again.Input[0] == "mutated" || again.Capabilities.SupportedReasoningLevels[0] == "mutated" || again.BaseURL == "https://mutated.invalid" {
		t.Fatalf("snapshot mutation leaked into registry: %+v", again)
	}
}

func TestCapabilitySnapshotConcurrentWithCatalogReplacement(t *testing.T) {
	isolateProviderRegistry(t)

	provider := Provider("commandcode")
	replace := func(modelID string) error {
		module := normalizeProviderModule(provider, newCommandCodeProviderModuleWithModels(map[string]Model{
			modelID: newCommandCodeModel(modelID, modelID, 100_000, 65_536, UsageCost{}),
		}))
		if !providerRegistry.Replace(provider, &module) {
			return fmt.Errorf("provider %q not registered", provider)
		}
		return nil
	}
	if err := replace("dynamic-a"); err != nil {
		t.Fatal(err)
	}

	const iterations = 200
	errorsCh := make(chan error, 16)
	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		for index := 0; index < iterations; index++ {
			modelID := "dynamic-a"
			if index%2 == 1 {
				modelID = "dynamic-b"
			}
			if err := replace(modelID); err != nil {
				errorsCh <- err
				return
			}
		}
	}()

	for reader := 0; reader < 8; reader++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for index := 0; index < iterations; index++ {
				snapshot, ok := SnapshotProviderModelCapabilities(provider)
				if !ok || len(snapshot.Models) != 1 {
					errorsCh <- fmt.Errorf("inconsistent provider snapshot: %+v", snapshot)
					return
				}
				model := snapshot.Models[0]
				if model.ModelID != "dynamic-a" && model.ModelID != "dynamic-b" {
					errorsCh <- fmt.Errorf("unexpected model snapshot: %+v", model)
					return
				}
				if model.WireAPI != "commandcode-custom" || model.Capabilities.Tools != CapabilityUnknown || model.Capabilities.Reasoning != CapabilityUnknown {
					errorsCh <- fmt.Errorf("inconsistent capability facts: %+v", model)
					return
				}
			}
		}()
	}

	wait.Wait()
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func assertCapability(t *testing.T, name string, got, want CapabilitySupport) {
	t.Helper()
	if got != want {
		t.Fatalf("%s capability = %q, want %q", name, got, want)
	}
}
