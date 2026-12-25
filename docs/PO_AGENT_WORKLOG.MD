# PO Agent Worklog

## 2026-11-14 - Diagnose empty HTML Chat responses without rejecting valid SSE

- Upstream Pi #9790 reproduced against master 4115596 with localhost HTTP 200 text/html: only missing_finish_reason was surfaced (RED 0.028s). In the existing Chat missing-terminal failure path only, recognize a valid explicit text/html media type when that HTTP attempt delivered no SSE data events. Report typed parse/unexpected_content_type with status and fixed media type, never page content. No shared transport behavior change, URL rewriting or retry added.
- Preserve valid SSE even when mislabelled text/html, partial/usage/DONE-only missing-terminal behavior, missing/malformed media headers and non-2xx handling. Reset observation per HTTP response; do not widen ProviderHTTPStatusOf's non-2xx-only contract for HTTP 200.
- Final runtime full pkg/pigo race passed 45.227s; targeted race x3 passed 1.273s. Independent final target race x3 passed 1.161s and static review had no blocker. Localhost tests include 503-to-200 final-attempt isolation, exact request/OnResponse counts, preserved partial text/usage, and no private page echo. pkg/pigo vet passed. No live model, paid request, CI dispatch, merge or deployment; not a global Content-Type enforcement change.
## 2026-11-14 - Distinguish Responses content filtering from output limits

- Upstream Pi #11953 prompted a localhost Responses/Codex reproduction: explicit `incomplete_details.reason=content_filter` was discarded and classified as Length. Only this explicit incomplete reason now becomes `upstream_error/content_filter`; it is not an error.code. Missing, unknown and max_output_tokens reasons retain prior behavior. No automatic continuation, retry, filter bypass, or paid validation.
- Preserve reported usage, partial output and tool-call audit evidence. SDK partial/tool-end events are not execution permission. Actual Pigo-to-Engine ordinary/gated tests confirm zero tool execution, zero gate calls, one HTTP request; final error is authoritative.
- Baseline RED 0.012s; final targeted race x3 pigo 1.498s / agent 1.590s. Independent Engine race x3 1.197s and static review passed. Final full pkg/pigo race 55.315s, full agent race 11.809s and both package vet checks passed.
- Isolated application atop PR263-273 integration d8d93d59 was clean. Targeted combination race x3 pigo 2.043s / agent 1.362s; separate invalid_usage+content_filter test 1.175s verifies usage validation retains priority. This is targeted combination evidence, not a new full combination suite. No release, merge or CI dispatch.
## 2026-11-14 - Reject empty Chat tool-use terminals

- Reproduced upstream Pi #2119 third symptom: tool_calls/function_call finish reasons with no actual calls produced ToolUse and a silent successful Engine stop (SDK RED0.025s, independent Engine RED0.013s). Reject only final ToolUse with zero parsed calls as response_parse_error/missing_tool_call. No invented tools, retry, or model continuation.
- Keep partial text/usage, normal Stop/Length/unknown handling and valid tool_calls carrying the legacy function_call finish reason. Legacy delta.function_call itself was already unsupported and this patch does not add support. Distinct from #10299's present-but-malformed entry, which existing identity validation handles.
- Final targeted race x3 pigo1.181s/agent1.135s; independent Engine1.136s and static review passed. Full agent race11.381s and package vet checks passed. First full pigo run failed an initially incorrect test expectation about usage after unknown terminal plus the pre-existing two-second dropped-delta producer test; corrected test only. Second full run failed only that old producer deadline. No timeout change: standalone producer race x3 passed5.073s; final reduced-concurrency full pigo race passed57.523s. These observations do not establish load as the cause.
- Clean isolated application atop263-273 plus274; targeted ChatHTML/usage/content-filter/empty-tool checks race pigo1.972s/agent1.154s, not a full combined suite. No live provider, paid call, merge, release or CI dispatch.
## 2026-11-14 - Detect missing dedicated DeepSeek terminal

- Actual localhost audit reproduced partial DeepSeek content followed by EOF without finish_reason returning successful Stop. Track a nonblank finish_reason and reject missing terminal as stream_interrupted/missing_terminal before finalization; [DONE] alone is insufficient. Preserve existing partial snapshot and reported usage, no retry or tool-end/done success events.
- Explicit upstream error keeps its existing Done(Error)/message behavior; valid finish plus EOF remains compatible. This does not add full raw-argument audit retention: partial tool state remains as previously decoded, and normal-finalization-only RawArguments behavior is unchanged. A fixture with unclosed argument JSON verifies final error and no ToolCallEnd.
- Target race x3 initial1.164s, final test-only unclosed-argument coverage1.515s; final runtime full pkg/pigo race44.337s and vet passed. Independent parent target1.090s/static review passed. Patch applies cleanly to dedicated DeepSeek replay commit5cc9279 in an isolated worktree; this is apply-check evidence, not a combined full test.
- Official contract checked: https://api-docs.deepseek.com/api/create-chat-completion/ describes final non-null finish_reason and usage before DONE. No live model, paid calls, automatic retry, merge, release or CI dispatch.
## 2026-11-14 - Validate dedicated DeepSeek usage snapshots

- Localhost damaged usage reproduced negative output/total/cost and MinInt prompt minus cache-hit wrapping to MaxInt. Check existing token fields for nonnegative values, cache hit/miss not exceeding prompt, and representable prompt/output and selected input/cache/output sums before any Usage/Cost mutation. Reject with response_parse_error/invalid_usage; keep prior valid usage and partial output. This replaces old cache-hit-over-prompt clamping with rejection of an invalid official snapshot, not support for partial usage deltas.
- Preserve legacy positive cache-miss precedence and zero/omitted miss fallback, all-cache inputs, reported total and existing pricing. Do not infer or repair total conservation, copy xAI accounting, infer production bills from pathological fixtures, or add meaning to costs/reasoning beyond existing fields. Official prompt includes cache hits: https://api-docs.deepseek.com/api/create-chat-completion/ .
- Final runtime full pkg/pigo race42.012s and vet passed; target race x3 initially1.511s/final test-only strengthening1.781s. Independent review no blockers and target1.280s. Tests cover each invalid count, MaxInt boundaries, all-cache, preserved inconsistent-but-representable positive miss/unknown total, and actual HTTP valid snapshot followed by invalid snapshot with one request/one error/no Done.
- Independent replay5cc9279 + EOF + this usage patch apply cleanly; scoped DeepSeek race x3 passed1.288s. Not a combined full suite. No live calls, extra fees, retry policy changes, merge/release/CI dispatch.
## 2026-11-14 - Reject missing dedicated Mistral terminal

- Localhost partial-output EOF falsely completed as Stop. Track a nonblank finish_reason and reject EOF/[DONE] without it as stream_interrupted/missing_terminal before finalization. Preserve existing partial and reported usage; never synthesize retry or ToolCallEnd. Existing explicit upstream-error handling and valid finish+EOF remain unchanged. A legitimately empty content response with stop stays valid; empty EOF/usage-only EOF do not.
- This changes no finish-reason mapping. Official Mistral Python stream-choice enum (blob a6f7409479262e75a357c108400adb3ec25b02e7) lists stop/length/error/tool_calls with unknown strings allowed. The content_filter test merely locks prior unknown-string compatibility, not a claim of an official Mistral safety outcome. model_length remains a pre-existing alias. No Google policy changes or numeric-usage changes included.
- Localhost RED0.013s; first copied fixture erroneously expected unknown content_filter to map Error and was corrected without runtime expansion. Corrected target1.587s; final independent targets including pure-empty/usage-only and unknown controls race x3 1.695s/static no blockers. Final full pkg/pigo race42.528s and vet passed. Unclosed tool args retain existing partial decoding only, not a new full raw-history preservation contract.
- Official https://docs.mistral.ai/api/endpoint/chat . No paid/live calls, automatic retry, merge, release, or manual CI dispatch.

## 2026-11-14 - Reject explicit tool-index identity collisions

- Reproduced upstream Pi #11881/#11908 on master 755e003: distinct named call IDs at one Chat Completions stream index silently yielded a successful toolUse with concatenated arguments and an overwritten ID. Reject that explicit conflict as response_parse_error/tool_call_index_collision before mutating the existing call; do not guess a split or retry.
- This is deliberately not universal identity validation: unnamed ID refreshes/late IDs remain compatible, as do repeated matching IDs and distinct parallel indices. Callers must honor terminal error outcomes and not execute partial tool events.
- Original wire regression fails before the guard. Independent review completed. Full pkg/pigo race passed (44.284s), vet passed; targeted repeat tests cover collision diagnostics/identity preservation and compatibility. No live-provider validation, release or deployment.

## 2026-11-13 - Pi instruction-role issue audit

- Compared upstream Pi #12101 with master ae4e17f; reproduced unknown-endpoint developer default and ignored explicit capability on non-reasoning models in Chat and Responses. Unknown endpoints now use system unless explicitly opted in; native OpenAI/Codex defaults are retained.
- Go 1.26.5 full pkg/pigo tests, race and vet passed; original code fails the new regression. No live calls or deployment. See docs/pi-issue-audit-20261113.md.
## 2026-11-13 - Compatible-provider typed streaming content

- Investigated upstream [pi #7062](https://github.com/earendil-works/pi/issues/7062), the [Databricks content reference](https://docs.databricks.com/aws/en/machine-learning/foundation-model-apis/api-reference), and [Mistral reasoning chunks](https://docs.mistral.ai/inference/conversations/reasoning). The Go failure differs from JavaScript's `[object Object]`: string-only `delta.content` decoding aborts on a typed array, including the message fallback.
- Decode plain strings/null and typed text, Databricks reasoning summary-text, and Mistral thinking parts. Preserve whitespace and emit reasoning separately; reject unknown/malformed types rather than silently dropping content. Parse each entire content value before emitting any of its parts. Keep existing terminal/finish checks unchanged.
- Red baseline: both HTTP SSE typed-content fixtures failed with array-to-string JSON decoding errors before the fix. Added delta/message, nested reasoning, unknown/malformed shape, no-partial-array, and missing-finish regressions. Updated the diagnostic field-type fixture to a still-invalid reasoning field because empty content arrays are now supported; unsupported content retains a structured parse diagnostic through streaming, cloning, and persistence.
- Validation: Go 1.26.10 targeted tests passed with race; `go vet ./pkg/pigo` and `git diff --check` passed. Full `go test -race ./pkg/pigo -count=1` passed (33.816s). Local fixtures only; no live provider, paid calls, deployment, or manual CI dispatch. Existing shared text/thinking block aggregation is unchanged; opaque reasoning-signature replay is outside this fix.

## 2026-07-28 - Core review remediation

- Removed stale provider-scope policy from `AGENTS.md`; provider scope remains a product/documentation concern rather than an agent rule.
- Returned refreshed OpenAI OAuth credentials through an external callback and coalesced concurrent refreshes without storing credentials in the library.
- Enforced request timeouts and cancellation, isolated cached Codex WebSockets by endpoint/account/session, rejected truncated Anthropic streams, and wired response/observer callbacks.
- Preserved message/context metadata during transforms and JSON round trips, including trailing synthetic tool results.
- Verified with focused regressions, `go test ./... -count=1`, `go vet ./...`, and `go test -race ./... -count=1`.

## 2026-07-28 - Upstream request header parity

- Aligned model and request header precedence with `pi-ai`, including Kimi's `KimiCLI/1.5` model header and request-level overrides used by agent extensions.
- Aligned OpenAI Codex SSE and WebSocket identity headers with upstream `pi`, including the platform UA and protected authentication, account, originator, and transport headers.
- Removed the non-upstream Codex `conversation_id` header and stopped generating an SSE request ID when no session ID is supplied.
- Verified with focused and race-enabled header regressions, `go test ./... -count=1`, `go vet ./...`, and Linux, Darwin, FreeBSD, Solaris, and wasm package builds.

## 2026-07-28 - Command Code provider

- Ported the actively maintained `pi-commandcode-provider` v0.4.2 wire protocol into the native `commandcode` provider and `commandcode-custom` API module.
- Matched the extension payload, streaming events, retry rules, model identity headers, and Node fetch user agent while preserving request-level header overrides.
- Kept credentials external through `COMMANDCODE_API_KEY`, explicit API keys, or caller-supplied auth; no Command Code browser login, auth-file reads, or persistence were added.
- Registered a deterministic snapshot of the public Provider API model list and the extension's known price table, avoiding hidden network I/O during provider initialization.
- Verified with focused protocol regressions, repeated Codex timeout coverage, `go test ./... -count=1`, `go vet ./...`, and `go test ./... -race -count=1`.

## 2026-07-29 - Command Code review remediation

- Replaced the incomplete extension-era price table with an explicit price entry for every built-in Command Code model, sourced from Command Code's current official pricing table; missing entries now fail closed instead of appearing free.
- Preserved standard JSON Schema tool parameters without lossy conversion and retained conversion only for `kind`-based internal schemas.
- Added Qwen 3.7 Plus long-context tier calculation and bumped the feature release version to `0.3.0`.
- Verified with focused Command Code regressions, `go test ./... -count=1`, `go vet ./...`, and `go test ./... -race -count=1`.

## 2026-08-02 - Command Code v0.4.2 capability parity

- Added validated Provider API model discovery and registry refresh, including `COMMANDCODE_MODELS_URL` and `COMMANDCODE_API_BASE`; the CLI refreshes before Command Code model listing and requests.
- Added browser-assisted `pigo login commandcode`, CSRF state validation, localhost callback/CORS handling, manual-key fallback, and v0.4.2-compatible environment and auth-file lookup.
- Retained the native Go streaming, retry, tool, usage, and pricing implementation; dynamically discovered models without known pricing follow upstream's zero display-cost behavior.
- Review remediation closes the localhost callback server before blocking on manual-key fallback and keeps the provider-agnostic model listing available with the registered catalog when live Command Code discovery is unavailable.
- Added hermetic discovery, auth-shape, callback-server, browser-login, registry-swap, CLI-refresh, and gated live-request coverage; finalized the release version as `0.4.1`.
- Verified the real Provider API catalog (50 models, including the two models missing from the old snapshot), a live free-model generation, focused and repository-wide tests, vet, race tests, and `v0.4.1` Windows/Linux/macOS amd64/arm64 release builds.
- Prepared five `v0.4.1` platform archives plus `SHA256SUMS.txt` under `dist/release-v0.4.1`.

## 2026-07-29 - pi-agent-go dependency pin (migrated record)

- Updated the former `pi-agent-go` root and LangGraphGo modules to Go 1.26.2 and `github.com/Icatme/pi-go v0.3.0`, replacing development-only cross-repository paths with the tagged dependency.
- Updated the Codex session regression to omit `conversation_id` while preserving `session_id` and `x-client-request-id`.
- The original root and nested tests passed; the record also identified pre-existing root vet and race findings that were carried into the merge remediation below.

## 2026-08-04 - Merge pi-agent-go into pi-go

- Imported the full `pi-agent-go` Git history, moved the runtime to `agent`, renamed the package to `agent`, and changed imports directly to `github.com/Icatme/pi-go/agent` without a legacy compatibility package.
- Kept the dependency direction `agent -> pkg/pigo`; moved LangGraphGo and runnable examples into nested modules coordinated by `go.work`, isolating LangGraphGo and Mattermost dependencies from the root module.
- Preserved the uncommitted Codex header regression from the source worktree, removed captured example logs, and consolidated package documentation and testing entrypoints into this repository.
- Fixed imported test-only vet findings and synchronized parallel event collection so the merged repository passes race detection.
- Verified the focused Codex header and parallel-event regressions, `.\scripts\test.ps1`, `go vet ./...`, and `go test -race ./... -count=1` in the root, LangGraphGo, and examples modules.

## 2026-08-05 - Command Code v0.4.3 model-cache parity

- Aligned pigo with the latest stable `pi-commandcode-provider` v0.4.3 model-loading behavior: validated live discovery, atomic Pi-compatible v1 cache writes, cached offline fallback, and a non-fatal empty catalog on the first offline load.
- Added `COMMANDCODE_MODELS_CACHE` and `PI_CODING_AGENT_DIR` path handling, structured live/cache/empty results, registry replacement, and CLI warnings that preserve usable cached models.
- Verified compatibility by loading the cache written by the installed Pi plugin, simulating an offline provider, and completing a real `gpt-5.6-luna` request that returned `PIGO_ALIGNED`.
- Passed focused tests, `.\scripts\test.ps1` across the root, LangGraphGo, and examples modules, `go vet ./...`, and `go test -race ./... -count=1`.

## 2026-08-05 - Remove unused LangGraphGo adapter

- Deleted the `adapters/langgraphgo` nested module, including its node, session, supervisor, and adapter-only tests.
- Removed the adapter from the repository test script and current architecture/runtime documentation; retained graph and multi-agent orchestration as explicitly outside the `agent` core boundary.
- Removed the now-unnecessary `go.work` and `go.work.sum`; the examples module already resolves the root through its local `replace`, and independent module loading avoids its legacy Mattermost graph conflicting with split genproto modules.
- Made the multi-module test script set and restore `GOWORK=off` so each module is validated against its own dependency graph.
- Verified the root and examples modules with `.\scripts\test.ps1`, `go vet ./...`, and `go test -race ./... -count=1` under `GOWORK=off`.

## 2026-08-05 - Public repository metadata and README

- Added a concise GitHub About description, a pkg.go.dev homepage, and provider/runtime topics for the public repository.
- Updated the root README with public-facing highlights, release and package-documentation badges, install commands, package navigation, and links to agent documentation and examples.
- Clarified that the merged `agent` package is available from `master` but is not part of the current `v0.4.1` tag.
- Verified all relative README links, `git diff --check`, root and examples tests through `.\scripts\test.ps1`, and `go vet ./...` in both modules with `GOWORK=off`.

## 2026-08-08 - OpenCode Go provider

- Added the native `opencode-go` provider with `OPENCODE_API_KEY` authentication and a deterministic 2026-08-08 snapshot of Pi's 18 active, tool-capable models from models.dev.
- Matched Pi's per-model routing across OpenAI Chat Completions, OpenAI Responses, and Anthropic Messages, including the MiniMax M2.7 and Qwen 3.6 overrides.
- Added the shared `openai-completions` transport needed by the provider, with reasoning replay, Kimi/DeepSeek/Qwen thinking controls, tool calls, images, usage, cache fields, retries, and terminal-event validation.
- Closed review findings by keeping parallel tool results contiguous before image attachments, preserving `cache_write_tokens`, and applying cloned model-level long-context pricing tiers from models.dev.
- Added hermetic protocol/routing coverage and a gated live OpenCode Go request; no live subscription request was run during this change.
- Finalized the backward-compatible feature release as `v0.6.0`, including the package version, examples dependency pin, and release-facing agent installation guidance.
- Verified with focused provider and CLI tests, `go test ./... -count=1`, `.\scripts\test.ps1`, `go vet ./...` in the root and examples modules, and `git diff --check` under `GOWORK=off`.

## 2026-08-09 - Agent core safety parity

- Hardened the single-agent loop against truncated tool calls, active reset,
  late progress, cancellation during preflight, and hook-mutated invalid args.
- Added per-tool sequential execution, all-results termination hints,
  turn-boundary prepare/stop hooks, automatic transport defaults, cached
  WebSocket selection, and model-aware maximum reasoning support.
- Added pinned, actively maintained JSON Schema validation with focused offline
  and race regressions; no live provider test was run for this change.

## 2026-08-09 - Agent runner and flat event streams

- Added a stateless asynchronous Runner with cloned snapshot boundaries,
  lossless bounded events, run metadata, and concurrent-safe Wait/Close.
- Flattened assistant update metadata onto AgentEvent and made AssistantStream
  cleanup explicit and cancellation-aware across the built-in adapters.
- Added lifecycle, backpressure, adapter, cancellation, race, and vet coverage;
  no live provider test was run for this change.

## 2026-08-09 - Durable agent sessions and compaction

- Added the `agent/session` child package with memory and versioned append-only
  JSONL repositories, lane branches, strict pure replay, and detached reads.
- Added provider-independent compaction that only cuts complete user turns and
  preserves assistant tool-call/result groups.
- Excluded pi-agent's explicitly pre-convergence operation/Harness protocol;
  session, race, vet, repository safety, and crash-tail tests passed without a
  live provider request.

## 2026-08-09 - Task agent tools and structured reflection

- Added a strict task-only `prebuilt.AgentTool` over isolated child Runners,
  including automatic parent-run lineage, transient child-event forwarding,
  and depth, per-child turn, and timeout limits.
- Kept child termination and internal events outside the parent transcript and
  converted only the final child output into a normal parent tool result.
- Replaced reflection keyword matching with typed accept/revise evaluations,
  strict JSON model output, complete request replay, and one evaluation for
  every generated draft.
- Added ordinary, race, vet, cancellation, ownership, lineage, and example
  coverage; no live provider request was run for this change.

## 2026-08-09 - Targeted tool approval checkpoints

- Added generic whole-batch tool gating and exact pending-batch resume to the
  single-agent core without adding graph or supervisor orchestration.
- Added `agent/checkpoint` with strict versioned envelopes, revisioned CAS,
  targeted partial approval/rejection, single-use capabilities, and a
  process-local memory store.
- Kept resumable bindings static by rejecting `ToolResolver` and
  `PrepareNextTurn`; canonical argument bindings re-interrupt on parser/hook
  drift, survive JSON number/type normalization, and preserve the original
  MaxTurns budget across attempts.
- Made pending state fail closed across Run/Continue/Resume, and made
  pre-execution resume failures return the intact original batch to a new set of
  single-use interrupt IDs before exposing the terminal event.
- Documented the trusted secret-bearing Store boundary and the non-exactly-once
  terminal-CAS failure case (`StatusIndeterminate`, `Persisted=false`).
- Added ordinary, race, vet, strict-codec, concurrency, lifecycle, ownership,
  stale-decision, and side-effect regressions; no live provider request was run.

## 2026-08-11 - Bounded external input turn loop

- Added the `agent/turnloop` child package as a bounded, non-blocking external
  input boundary over sequential stateless Runner invocations and one persistent
  snapshot.
- Added explicit next-run, steering, and follow-up delivery, graceful draining,
  cooperative immediate cancellation, Runner-compatible cloned results, and
  single-consumer ordered event draining without moving queue policy into the
  root runtime.
- Kept Eino-style active-turn safe-point preemption, graph orchestration,
  checkpoint resume, and persistence out of this layer; no live provider
  request was run for this change.

## 2026-08-11 - v0.7.0 agent runtime release

- Merged the six reviewed agent-runtime PRs in dependency order while
  preserving their commit ancestry on `master`.
- Finalized the pre-1.0 minor release as `v0.7.0` for the new Runner, session,
  AgentTool, checkpoint/HITL, TurnLoop, and core-safety contracts.
- Updated the package version, examples dependency pin, and release-facing
  agent installation guidance without modifying unrelated dependency versions.
- Verified root and examples tests, race tests, vet, module integrity, semantic
  tidy state, and diff cleanliness; no live provider request was run.

## 2026-08-12 - v0.7.1 CommandCode usage accounting release

- Fixed CommandCode cached input accounting so `Usage.Input` contains only
  uncached input, preferring `noCacheTokens` and otherwise subtracting cache
  reads and writes from the provider-reported total input.
- Counted cache writes in CommandCode long-context tier selection and added
  regression coverage for explicit, derived, malformed, and clamped usage.
- Bumped the patch release surfaces to `v0.7.1`; no `ai-relay` compatibility
  workaround was added because the defect belonged to the provider parser.
- Verified root and examples tests, race tests, vet, module integrity, semantic
  tidy state, and diff cleanliness; no live CommandCode request was run.

## 2026-08-20 - pi-mono provider P0 parity

- Preserved ordered OpenAI-compatible `reasoning_details` in the existing
  thinking signature and replayed only validated summary, encrypted, and text
  details without adding a legacy tool-call compatibility path.
- Added Kimi top-level `cached_tokens` accounting with normalized usage totals,
  exposed DeepSeek V4 Flash low reasoning on OpenCode Go, and retried the exact
  transient request-buffer failure across pre-output Responses, Codex, and
  Completions SSE streams without replaying streams that already emitted output.
- Added streaming, replay, usage, request-wire, retry-classification, real SSE
  retry, and no-duplicate-output regressions. Verified root and examples tests
  and vet, `pkg/pigo` race tests, module integrity, and diff cleanliness; no live
  provider request was run.

## 2026-08-20 - OpenCode Go stability contracts

- Made OpenAI Responses honor explicit zero retries and classified structured
  usage-limit, quota, and billing 429 responses as terminal while retaining
  opt-in transient HTTP and pre-output SSE retries.
- Refreshed the stable OpenCode Go catalog to the 20 documented active models,
  corrected Anthropic routes, and added GPT-5.6 Luna max reasoning.
- Kept OpenCode Go usage token-only across Responses, Completions, and Anthropic
  aggregation even if price metadata is injected; aligned compatible cache
  aliases with pi-mono's documented precedence.
- Added catalog, routing, retry, cache precedence, and three-protocol token-only
  regressions. No paid live request, release, or deployment was performed.

## 2026-08-31 - v0.7.2 OpenCode Go structured output

- Fixed the model-scoped capability contract that rejected GPT-5.6 Luna
  `json_object` and strict `json_schema` output before sending a provider request.
- Kept mixed-protocol OpenCode Go capabilities scoped to Luna rather than
  advertising structured output for every OpenCode Go model.
- Added hermetic capability regressions and an opt-in live Luna structured-output
  test; verified the live OpenCode Go Responses endpoint with strict JSON Schema.

## 2026-08-31 - v0.7.3 stateless Responses reasoning replay

- Preserved `status` and `encrypted_content` from terminal Responses reasoning
  items so same-model stateless continuations can replay the complete provider
  payload instead of a lossy summary.
- Accepted terminal-only `reasoning_text` items when a provider omits reasoning
  summary events, covering native DeepSeek Responses as well as OpenAI.
- Added a hermetic terminal SSE regression and advanced the package release to
  v0.7.3 for ai-relay's portable Responses contract.

## 2026-08-31 - v0.8.0 provider/model capability snapshots

- Added an extensible capability query with exact model lookup and deterministic
  provider snapshots for wire API, streaming, tools, structured output,
  reasoning tiers, temperature, top_p, and parallel calls.
- Added exact OpenAI registry facts for `gpt-5.6`, `gpt-5.6-sol`,
  `gpt-5.6-terra`, and `gpt-5.6-luna`, including their Responses capability
  surface, reasoning levels, and limits.
- Unified Responses reasoning effort normalization through each model's
  `ThinkingLevelMap` and clamp semantics, keeping GPT-5.6 payloads aligned with
  the advertised `none`/`low`/`medium`/`high`/`xhigh`/`max` surface.
- Added typed `top_p` and optional `parallel_tool_calls` options for the OpenAI
  Responses adapter, preserving the existing default `true` while serializing
  explicit `false`; other wire APIs remain fail-closed for these capabilities.
- Added explicit `UsageReported` evidence across provider parsers, failed
  Responses, stream retry gates, hosted-tool usage/cost aggregation, Responses
  cache-write accounting, message cloning, and context replay so reported
  all-zero usage stays distinct from no usage.
- Kept omitted dynamic Command Code facts explicit and fail closed, without
  model-name inference or adding AI Relay routing and resilience policy.
- Added static, dynamic, mixed-wire, missing-fact, deep-copy, and concurrent
  catalog replacement regressions. Root and examples tests, race tests, vet,
  and module verification passed; tidy was content-clean apart from existing
  `go.sum` line endings. Bumped the feature version to `v0.8.0`; no live
  provider request, tag, or release was run.
- Replaced the OpenAI Responses API-wide sampling claim with exact model facts:
  GPT-5.1/5.2/5.4 allow `temperature` and `top_p` only at `none`, while the
  registered GPT-5.6 family records its `medium` default and supported levels;
  undocumented model/provider combinations remain unknown and fail closed.
- Reject invalid sampling/reasoning combinations before network dispatch, and
  expose each registered model's exact base endpoint in capability snapshots so
  downstream plans can freeze both capability and dispatch identity.
- Kept the capability contract unversioned and the package at `v0.8.0`; this
  follow-up adds fields directly without schema-version branches or aliases.
- Verified the follow-up with root and examples tests, race tests, vet, builds,
  and module verification; tidy remained content-clean apart from the existing
  `go.sum` line endings. No live provider request was run.
- Removed README wording that presented untagged `v0.8.0` as an existing
  release; installation now uses the version-neutral `@latest` form while the
  local package version remains `0.8.0`.

## 2026-09-03 - v0.8.1 failed Responses metadata

- Preserve the actual HTTP status, response headers, provider request ID, and
  `Retry-After` callback evidence when an OpenAI Responses request terminates
  on a non-2xx response before an SSE stream is established. This lets hosts
  distinguish a provider rate limit from a generic upstream failure and apply
  durable backoff without changing pi-go retry policy.
- Extended the existing no-retry usage-limit regression to prove one provider
  attempt and the complete 429 metadata callback. Bumped the patch release to
  `v0.8.1`; root tests, race tests, vet, and builds passed with `GOWORK=off`.
  The nested `switch-chat` example passed; `mattermost-chatbot` remains blocked
  by its pre-existing duplicate `google.golang.org/genproto` package graph,
  reproduced unchanged on the clean `v0.8.0` tag. No live provider request was
  added.

## 2026-09-07 - provider HTTP evidence and streaming boundaries

- Restrict `not_sent` evidence to the private standard transport created for a
  nil client. Preserve supplied clients and classify their failures as unknown,
  including registered protocols that hide an earlier successful dispatch.
- Preserve bounded error-body read failures and their error chains for SDK
  consumers. Keep redirect bodies lazy and bounded so unused long bodies do
  not stall normal redirects; close original bodies and observe each hop once.
- Add real local HTTP regressions for connection reuse, partial writes, proxies,
  TLS failure, cancellation, redirects, SDK entry points and cumulative SSE
  limits. Preserve successful streams, existing output and upstream call counts.
- Root-module tests, full race tests and vet passed with `GOWORK=off`; the SSE
  PR's exact original head also passed those checks independently. No real
  provider or production request was made.

## 2026-09-07 - v0.9.0 provider transport boundaries

- Advance the package and examples dependency to v0.9.0 for the HTTP delivery
  observation API, private default transport and bounded HTTP/SSE behavior.
- Keep supplied HTTP clients unchanged; callers that customized global HTTP
  clients or transports must pass their client explicitly to retain that setup.
- The source release includes the reviewed PR #10 and #11 commits; root and
  examples modules passed tests, full race tests and vet without skipped tests.

## 2026-09-07 - provider account quota queries

- Added the optional provider-level `QuotaQuerier` contract and Command Code
  account adapter, keeping balance pools, rolling windows, subscription data,
  and unavailable sections distinct from per-request model usage. Optional
  amounts follow the cc-switch usage-data reference; missing values stay unknown.
  Command Code keeps monthly/purchased/free pools separate with nonnegative
  remaining amounts in provider credits, without an assumed USD conversion.
  Window scope names only the monthly pool; purchased credits bypass those
  windows, following the official usage policy.
- Added `pigo quota [--json] <provider>` with existing CLI auth loading, separate
  balance/window output and known pool scope, partial-result warnings, and
  nonzero query/output errors.
  Documented provider registration, auth/context options, alpha endpoint scope,
  and the absence of model refresh, generation, retries, or quota caching.
- Verified focused quota CLI regressions, the full CLI package tests and race
  tests, and CLI vet with `GOWORK=off`; formatting and diff whitespace checks passed.
- Integration validation built the CLI and successfully read real Command Code
  credits, windows, and subscription using its three account GET endpoints.
  No model generation, account mutation, commit, push, or release was performed.
- Final validation passed the checked-in root/examples test script, full
  `pkg/pigo` and CLI race suites, root vet, and the checked-in CLI build script.
  The final compiled `bin/pigo.exe quota --json commandcode` returned the three
  credit pools, monthly-scoped windows, and subscription with no unavailable
  sections. All validation used `GOWORK=off`; live model tests stayed disabled.

## 2026-09-07 - v0.10.0 provider quota integration

- Rebase the quota feature onto the existing v0.9.0 mainline while preserving
  both the transport-boundary and account-quota work records.
- Advance the package version and nested examples dependency to v0.10.0 for
  the optional provider quota interface and Command Code account implementation.
- Root and examples modules passed tests, full race suites, and vet with
  `GOWORK=off` and live model tests disabled. Quota source was unchanged by
  integration; the version bump adds no further provider request.
- Integrate locally into master; remote publication and release tagging are
  outside this merge and version-bump step.

## 2026-09-11 - pi upstream and CommandCode v0.6.4 follow-up

- Follow the applicable AI/agent changes from [pi-mono f3c672245](https://github.com/badlogic/pi-mono/commit/f3c672245d25ef2283ffc0d9cdec8a5482651103)
  and [pi-commandcode-provider v0.6.4](https://github.com/patlux/pi-commandcode-provider/releases/tag/v0.6.4).
- Run next-turn preparation only after the stop decision and confirmation that
  another turn will run. Persist requested and effective thinking separately;
  model switches and runtime setters resolve them atomically, including restore
  and resume. Custom backends can supply a pure thinking resolver.
- Add explicit Responses cache-mode/output-limit controls, capability-aware
  Codex Off normalization, and linear accumulation of reasoning details without
  rewriting earlier event snapshots. Clone the activated compatibility switches.
- Update native/Codex catalogs with Astra and current DeepSeek Flash semantics,
  including user/tool images and top-level reasoning effort. Remove retired
  Codex GPT-5.4/mini and native deepseek-v4-flash entries; CLI/examples default to
  GPT-5.5. Add OpenCode Go session headers and current Mistral effort routing.
- Port CommandCode v0.6.4 metadata/pricing and native Provider API preference.
  Only a complete 403 upgrade_required response selects generate; route caching
  is bounded and isolated by endpoint and credential. Preserve HTTP evidence,
  one logical Observer lifecycle, and actual response protocol provenance for
  multi-turn reasoning/tool replay. Fix generate failure/abort handling,
  interrupted-tool history, image serialization, session headers and ZDR input.
- Final integration exposed a pre-existing Responses/Codex completion race:
  results could be returned before transport cleanup. A blocking-close regression
  failed on the original 38c3a4e HEAD in all four direct/simple SSE cases. Move
  successful stream finalization to the provider after body close/WebSocket
  release; the focused race regressions then passed ten consecutive runs.
- Final validation passed root and examples module `go test ./... -count=1`,
  `go test -race ./... -count=1`, and `go vet ./...`, all with GOWORK=off.
  Formatting/diff checks passed. Built `bin/pigo.exe` with the checked-in script
  and verified the compiled Codex/DeepSeek model listings. Live model tests
  stayed disabled; no dependencies, package version, commits, pushes or releases
  were changed. Removed the temporary baseline worktree after reproduction.
## 2026-09-11 - Follow-up review fixes

- Fix all four confirmed review findings without broadening the provider or
  agent surface. Add regressions that fail before each fix and pass afterward.
- Preserve dequeued steering/follow-up input when next-turn preparation fails
  or is canceled. Save it once in the durable transcript and invocation events;
  Run, Continue and tool-resume tests cover order, retry and temporary context.
- Keep inherited model defaults out of the snapshot's explicit model selection.
  Resolve the effective model and thinking per turn; test dynamic definitions,
  restore, clearing/setting an explicit model and temporary turn overrides.
- Preserve CommandCode Off support in its effort map. Catalog regressions and
  eight local HTTP agent cases cover default/explicit Off on Claude/OpenAI native
  requests and the upgrade-required generate fallback.
- Report uncached DeepSeek input separately from cache hits, and calculate the
  request cost from token usage instead of returning per-million-token rates.
  Local SSE tests cover Pro/Flash, direct/simple streams, Done/Result, omitted
  cache-miss counts, uncached/fully-cached input and reported zero usage.
- Independent review found no further issue in these fixes. Root and examples
  modules passed full tests, full race suites and vet with GOWORK=off; formatting
  and diff checks passed. Rebuilt bin/pigo.exe and checked its DeepSeek listing.
  Validation used local fixtures; live model tests remained disabled.

## 2026-09-11 - pi-go v0.11.0 module version

- Advance the package version and nested examples dependency to v0.11.0 for
  the upstream AI/agent follow-up, CommandCode v0.6.4 transport and catalog, and
  reviewed runtime/accounting fixes recorded above.
- Prepare the user-authorized master commit and annotated v0.11.0 module tag
  so JZBeacon and AI-Relay can pin a downloadable version.
- After the version bump, root and examples full tests, vet, tidy-diff and module
  verification passed with GOWORK=off. Normalize local checksum line endings
  for tidy-diff; checksum contents and external dependency versions are unchanged.
  Rebuilt the Windows CLI and verified its displayed version is 0.11.0.
  The preceding full race validation covers the unchanged implementation.

## 2026-09-11 - pi-go v0.11.1 completion event lifecycle fix

- Complete and CompleteSimple now drain their private event streams before
  returning, releasing dispatch goroutines and partial response snapshots.
- Preserve explicit Stream/Result event consumption and observer callbacks.
  Regression tests reproduce the old failure for success, error, and canceled
  completions with more than 1024 events; full root tests, focused race, and vet pass.
- Apply the same fix to the deployed 1ed9651 provider baseline as v0.9.1 for
  JZBeacon, whose immutable route snapshots are incompatible with newer catalogs.
## 2026-09-12 - Stream cancellation and bounded event buffering

- Complete the stream lifecycle repair with cancellable dispatch, an idempotent Close method, release of queued snapshots and context callbacks, and preservation of the provider's final result after cancellation.
- Bound pending events by total count and estimated payload, evict deltas first, and report a terminal error when lifecycle events exceed the budget. PrintStream now cancels its own run when its writer fails.
- Reproduce cancellation against mainline v0.11.1 and the PR using the same test over the actual package: the old implementation retains a dispatcher after provider completion; the repaired implementation releases it in all three repeated runs.
- Validation on f7b1c5b passed focused regressions repeated three times, full root tests, pkg/pigo race tests and go vet. This integration supports the authorized downstream AI-Relay and JZBeacon dependency updates; no production deployment is included.

## 2026-09-12 - pi-go v0.11.2 GitHub release

- Advance the package version and nested examples dependency to v0.11.2 for the merged stream cancellation, bounded event buffering, and writer-failure cancellation repairs.
- Validate root and examples with GOWORK=off: full tests, full race suites, vet, module verification, and tidy-diff all pass. Normalize checkout-only checksum line endings; checksum contents and third-party dependency versions are unchanged. Live provider tests remain disabled.
- Prepare the authorized annotated tag and GitHub Release from this mainline candidate. Build the Windows amd64, Linux amd64/arm64, and macOS amd64/arm64 CLI archives from the resulting clean commit, with SHA256 checksums and remote download verification.

## 2026-09-22 - pi-mono provider correctness follow-up

- Follow the applicable provider fixes through [pi-mono v0.87.0](https://github.com/earendil-works/pi/releases/tag/v0.87.0): Google model-specific thinking mappings, Cerebras-only bodyless overflow detection, z.ai prompt-too-long recognition, Cloudflare HTTP 520 and Azure peak-load retry classification.
- Resolve Google thinking from model capabilities before mapping either discrete levels or token budgets. Omitted/Off reasoning disables thinking when supported, otherwise selects the lowest supported level without requesting thought summaries. Invalid mappings fail before HTTP I/O. Preserve custom thinking budgets through provider option conversions.
- Wire-level regression tests exposed that Google requests used the SDK's `config` envelope directly against REST, and `omitempty` dropped the zero budget needed to disable thinking. Emit `generationConfig` with explicit zero budgets, and put system instructions, tools and tool choice at the REST root. The model remains in the URL; Google `OnPayload` now receives this corrected REST shape instead of the former `model/config` envelope.
- Mark built-in Gemini 2.5 Pro Off as unsupported and use its minimum 128-token budget, consistent with [Google's Generate Content thinking contract](https://ai.google.dev/gemini-api/docs/generate-content/thinking). Flash still sends zero when disabled. No model-name fallback overrides declared effort mappings.
- Preserve retry bounds, quota/billing exclusions, one start event, partial output, and the no-retry-after-output boundary. Local HTTP/SSE tests cover both Responses and Completions, retry exhaustion, explicit zero retries, and capacity errors before/after visible output.
- Regression tests reproduced the old failures before repair. Focused tests and root/examples full tests passed; final root and examples `go test -race ./... -count=1` and `go vet ./...` passed with `GOWORK=off` and live provider tests disabled. Formatting and diff checks passed. No dependency/version changes, commits, pushes, or releases are included. Transcript and agent lifecycle interface migrations remain separate work.
- Fix the three follow-up review findings: resolve Google custom budgets per mapped level so partial overrides preserve the other levels' defaults, and use dynamic budget `-1` for unrecognized token-budget models. Document zero-valued custom budget fields as unset; explicit Off still sends zero when supported, while Pro retains its minimum budget.
- Recognize Cerebras bodyless HTTP 400/413 errors in the Go Completions transport's actual error format as well as the SDK format. Keep the rule provider-scoped and exclude other statuses and nonempty unrelated errors without changing transport error messages.
- Add HTTP request/response regressions for partial budgets across all levels, mapped defaults, Pro omitted/Off minimums, dynamic/custom budgets on unknown models, and Cerebras positive/negative cases across providers. The new tests failed before the fixes and passed afterward. Follow-up validation passed focused Google/overflow tests, root `go test -race ./... -count=1`, root `go vet ./...`, examples `go test ./... -count=1`, formatting and diff checks with `GOWORK=off` and `PIGO_LIVE_TEST=0`; no live-provider calls were made.
- Bump the package version and nested examples dependency to `v0.11.3`, including the provider correctness changes and all three review fixes in the local commit. Root and examples `go test ./... -count=1` passed again after the version bump with `GOWORK=off` and `PIGO_LIVE_TEST=0`; formatting and diff checks passed. This step does not create or push a tag or publish a GitHub Release.


## 2026-10-01 - pi-mono AI and agent follow-up through v0.99.2

- Follow the applicable changes from v0.87.0 through pi-mono origin/main
  `8ce69e9d2b171d173fe4b6b2b6256f1f4411e69d` (v0.99.2 plus 17 commits),
  read on 2026-10-01. Scope is provider correctness, catalog metadata and
  single-agent lifecycle/transcript semantics. Codemode/MCP, classifiers,
  image generation, new ChatGPT OAuth and experimental pi-durable are separate
  work; dynamic provider tool anchoring is not implemented.
- Track Responses function calls by item ID, call ID and output index rather
  than one current slot. Reject unfinished, ambiguous or malformed tool-use
  completion; preserve terminal reconstruction, partial error output and the
  no-retry-after-output boundary. SSE, Codex SSE and WebSocket regressions
  reproduce the old incomplete/interleaved call failures before repair.
- Map Mistral reasoning through declared ThinkingLevelMap for direct/simple,
  explicit Off and omitted preferences. Correct priority cost multipliers
  (GPT-5.5 2.5x, other models 2x), preserve same-model empty Anthropic signatures
  only with explicit capability, and recognize Z.AI CN prompt-length overflow.
  Claude 5.5 adaptive reasoning and unsupported Off/temperature follow metadata.
  New provider regressions failed before the corresponding repairs and passed
  afterward; no retries or fallback paths were added to mask protocol failures.
- Add current GPT-6 Sol/Luna/6.1 Sol, Claude Opus/Sonnet 5.5, Mistral and OpenCode
  stable model metadata from the upstream generator, models.dev and official
  provider docs. Remove confirmed deprecated OpenCode models; retain GLM-5.1
  whose absence did not establish retirement. Correct MiniMax/Qwen compatibility,
  native GPT-5.6 supported IDs/default context caps and Codex Sol costs. Set
  native mid-conversation-system support only from the upstream exact allowlist.
  Preserve the OpenCode token-only/zero-cost contract. The CLI default now uses
  active Kimi K3 rather than retired Kimi K2.6.
- Add OnProviderStreamEvent copied RawMessage/model callbacks across all current
  SSE/WS/generate protocols and option conversions, including the default agent
  adapter. Preserve unknown fields and exact JSON numbers before normalization;
  propagate callback causes and prevent retry or Codex transport fallback after
  callback failure. Existing Observer implementations need no new method.
- Replace ShouldStopAfterTurn with FinishTurn and AgentTurnDecision. Run it
  before TurnEnd for finalized assistant/tool turns, including error/aborted
  output and canceled resumed batches whose tool results committed. End preserves
  unread queues; Continue guarantees one more model request. PrepareRequest runs
  after admitted input/tool resolution and validates final replacement tools
  before I/O without rerunning the resolver. Add non-consuming PeekQueuedMessages
  and persist effective assistant ThinkingLevel through snapshots/provider JSON.
- Add declaration-only SystemMessage history: appended content, named section
  replacement/removal, tool additions/removals, clone/JSON round trips, provider
  normalization, native OpenAI system-position replay and collapse for other
  protocols. Initial configuration seeds a leading system message; restore and
  session compaction retain the resolved prompt/sections/current tools. Go sorts
  section keys and uses string system content. Request-local context pruning
  preserves durable history without duplicating declarations. Remove
  SetSystemPrompt; use appended system messages (Steer while a run is active).
- Add ToolResult.StructuredContent and explicit IsError, declaration OutputSchema,
  and public RunToolCall sharing argument validation and before/after hooks.
  Content replacement clears stale structured JSON; invalid structured JSON or
  non-serializable output schema is rejected. OutputSchema is metadata, not
  automatic output validation. Checkpoint runners reject PrepareRequest as they
  reject non-durable PrepareNextTurn overrides. Update in-repo callers, examples,
  tests and runtime migration docs without keeping old hook/setter aliases.
- Independent review exposed two new-hook boundary holes: replacement tools
  skipped schema validation, and canceled committed resume skipped FinishTurn.
  Both are corrected with regression tests. A standalone RunToolCall initially
  used gated preparation without a gate; reuse the ordinary preparation path.
- Validation with GOWORK=off and PIGO_LIVE_TEST=0: root and examples full tests,
  full race suites and vet pass. Final output-schema/error-reporting adjustments
  also pass all agent race tests. Formatting and diff checks pass. All protocol
  tests use local fixtures; live provider/account availability and UI acceptance
  are not claimed. No new third-party dependency, version bump, commit, push,
  tag or release is included; preserve the existing unpushed 0.11.3 commit.

## 2026-10-01: Repair the seven upstream-follow-up review findings

- Replay existing system history at any position without injecting its rendered
  prompt again. Reset retains one resolved system baseline with named sections
  and current tool declarations; both Agent and Engine reject system-only
  continuation without calling the model or consuming queued input.
- Fold an explicit prepared request prompt before transformation, then derive
  the model request from the transformed/converted messages. The provider
  adapter preserves that history, including removal of all system messages.
  Detached transformation input keeps durable history unchanged. An explicitly
  empty transcript remains empty in preparation rather than restoring config.
- Follow-up input now satisfies FinishTurn Continue before considering a request
  with no new input. Correct the earlier three-request test to require two,
  including a MaxTurns=2 regression, matching the pinned upstream scheduling.
- Public pigo transcript helpers accept value and pointer system messages.
  Serialization normalizes valid message pointers and rejects nil pointers with
  an error rather than panicking; section/tool metadata survives round trips.
- switch-chat stores its replaceable preset prompt in a named system section.
  Existing leading preset content is migrated when needed, preserving dialogue,
  later system changes and other declarations. Updated presets take effect in
  existing sessions without adding duplicate patches on reload.
- Regression cases reproduced the review failures before repair. Root and
  examples full tests, full race suites and vet pass with GOWORK=off and
  PIGO_LIVE_TEST=0. Formatting and diff checks pass. Provider tests use local HTTP
  fixtures; live provider availability and UI acceptance remain outside this
  validation. No dependency/version changes, commit, push, tag or release.

## 2026-10-01: Bump pi-go to v0.12.0 and prepare the master push

- Bump pkg/pigo.Version and the examples module requirement from 0.11.3 to
  0.12.0. Use a minor increment for new runtime/protocol capabilities and the
  removal of ShouldStopAfterTurn/SetSystemPrompt in favor of the new APIs.
- Include the validated upstream follow-up and seven review repairs in one
  source commit. Preserve the existing 53e37ca v0.11.3 commit as an ancestor;
  origin/master is unchanged after fetch and is one commit behind the old HEAD.
- Root/examples full tests, race and vet passed in the repair pass. After the
  version-only change, CLI tests and all examples tests pass; examples resolves
  the local module as v0.12.0. A compiled native CLI prints pigo 0.12.0.

## 2026-10-02: Design MCP Codemode with wazero

- Add docs/design-codemode-wazero.md as a draft based on Pi v1.0.0 and the
  official MCP Go SDK v1.8.0 / protocol 2026-07-28. Separate WASM execution,
  QuickJS scripting, MCP connectivity, exposure/search, nested tool lifecycle,
  branch storage and the task-facing application boundary.
- Verify dependency maintenance and Go-version requirements. Correct the Pi
  1.0 exposure baseline to four modes; MCP codemode maps to generic deferred.
  Specify hidden enforcement at discovery and execution, ordered pattern rules,
  cancellation, stdio process-tree ownership and checkpoint limitations.
- Re-run temporary compiled Windows probes outside the repository: QuickJS
  async calls, heap and loop deadlines, SDK default modern protocol, and HTTP
  JSON raw-number preservation under modern and legacy protocol versions.
  Record prototype limits, including unfinished SSE/stdio/concurrent raw capture
  and production trap mapping. These are feasibility evidence, not full parity.
- Documentation only. No product source/dependency/version changes, root or
  examples test runs, live provider checks, UI acceptance, commit or publication.
- Consolidate the two design reviews against master 5907151 and the exact
  unmerged PR14 head c10ba730dc2ca8063631433f2fda11dcaf52e045. Keep the selected
  route; narrow the first delivery to its caller-owned MCP sessions and explicit
  whitelist, with no additional task Runtime. PR14 tests were not rerun here.
- Specify machine-readable errors/execution facts, nested Suspend rejection,
  two-level scheduling, after-hook result projection, complete basic ledgers,
  pre-clone event budgets and host permits retained until actual executor exit.
  Separate raw/SDK cache/identity binding and atomic branch CAS into gated phases;
  document independent OAuth/HTTP POST replay control and final permission checks.
- Add a repository-external compiled Windows stack probe using the same pinned
  WASM. At 64 KiB and 512 KiB it catches RangeError and continues with 1+2=3.
  Correct the probe's initial InternalError expectation to the observed exception.
  Update acceptance cases and evidence limits; only documentation changes in repo.

## 2026-10-02: Review and merge PR13 and PR14

- Review PR13 at 533105a and stacked PR14 at c10ba73 in an isolated managed
  worktree. The optional MCP adapter does not implement the proposed Codemode
  runtime; the later execution-contract gates remain required.
- Reproduce examples tests failing before compilation with -mod=readonly:
  the root MCP SDK graph selects x/sys v0.41.0 but examples still requires
  v0.37.0. Synchronize only examples/go.mod and examples/go.sum in commit
  49910c79cf6266d0a29e31a26dfde39bb1536a64; readonly examples validation then passes.
- Confirm official SDK v1.8.0 was released on 2026-09-14 and upstream had a
  2026-10-01 commit. Its Go 1.25 minimum is compatible with the local Go 1.26.4.
- With GOWORK=off and both live-test flags disabled, focused Token Harbor/MCP
  tests, all root and examples tests, root/examples vet and build, and both
  module verifications pass. Race suites pass for pkg/pigo, agent and
  agent/mcptools. Formatting/diff checks pass; no live provider or UI acceptance.
- Mark both drafts ready and merge PR13 with its exact head, retaining ancestry
  at 75f0258106c2e4bb26b848de4c3aab411943201a. Retarget PR14 to master, push the
  integration fix, and merge its exact validated head at
  4398f8565ab82c460ddafc5fcfc20a35ef1187db. Linux CI passes for PR13's merge
  (run 36957879920) and PR14's final head (run 36957944107).
- Verify both PRs are merged, both reviewed heads are ancestors of master, and
  the final master tree equals the validated 49910c7 tree. Fast-forward the local
  master to 4398f85 after verifying the pending worklog and design bytes remain
  unchanged. Update the design's implementation baseline without committing the
  pending design work; no version bump, tag or release.

## 2026-10-02: Implement the first MCP Codemode delivery

- Commit and push the accepted design/worklog to master at e4de3c8, after
  verifying PR13 and PR14 are merged. Implement M1/M2/M3a in an isolated managed
  worktree on codex/mcp-codemode-minimal, with explicit sandbox/core/binding
  ownership and parent integration. No version bump, tag or release.
- Add standalone codemode with wazero v1.12.0 and embedded quickjs-wasi 3.6.2
  (637405 bytes, SHA256 d4c9375f2b1ca4dc95f72c8aa2982a7a9951ac8011490d79c6582df732b4bbd9).
  Retain the exact source ABI, MIT notices and digest-preserving attributes;
  verify current maintenance, Go1.25 compatibility and native Windows execution.
- Bound heap/linear memory/native stack, code/catalog/arguments/results,
  admission/completion bytes, output and diagnostic retention. Provide Promise
  orchestration, BM25 discovery, source options and invocation-local Store with
  atomic revision CAS/success-only commits. No hidden default timeout; the local
  service example explicitly sets five minutes. UTF-16 value caps and physical
  UTF-8 store caps are checked separately.
- Replace ToolExecutorFunc positional arguments with ToolExecutionContext in
  core, prebuilt, existing MCP tools and examples. Unify model/direct/child
  lifecycle; retain typed failures, original Go chains, partial results and
  independent local/remote execution facts. Check current permission after
  scheduling and in mcptools immediately before CallTool.
- Add explicit two-level ChildCaller capabilities, FIFO for sequential policy,
  actual-exit permits, complete 1024-call basic records and bounded after-hook
  child events. Reject nested Suspend without pending state or script replay;
  static checkpoints reject containers. Go-only host-owned ChildCalls survives
  parent hook failure independently of discarded raw Content/Details.
- Add agent/codemodetool and examples/mcp-codemode using caller-owned official
  SDK sessions, fixed explicit native/MCP leaf allowlists and only one model
  code declaration. Validate effective post-hook projections before events and
  records. Unsafe JS numbers reject before dispatch or after response with
  appropriate facts/reason codes; tool-declared MCP failures resolve envelopes.
- With GOWORK=off and both live-test flags disabled, native Windows Go1.26.4
  root/examples ordinary tests, full race suites, vet, build and module verify
  pass. Formatting for all 47 changed/new Go files passes with normalized line
  endings. The compiled local example returns 50 open issues and titles 3/6/9
  from 150 long-body records in four host calls.
- Regression coverage includes catchable 64/512-KiB stack limits, heap/linear
  limits, CPU/microtask deadlines, unsafe JSON, failed Store commits/CAS conflicts,
  schema drift, queued permission revocation, nested Suspend after a write,
  hook redaction/original error chains, all basic records beyond detail limits,
  actual host exit after VM cancellation, and bounded Close outstanding lists.
- Add CI execution/race and compiled-example matrix for Windows amd64, Linux
  amd64/arm64 and macOS amd64/arm64; execution results are reported by PR checks.
  Keep raw/cache/identity binding (M3b), managed connections/dynamic hidden
  exposure/transport replay guards (M4), and durable branch CAS (M5) separate.
  No raw-wire precision, arbitrary-session at-most-once, live provider or UI claim.

## 2026-10-02: Fix PR15 execution and JSON boundary findings

- Repair the eight review findings on codex/mcp-codemode-minimal: strict Unicode,
  executor panic cleanup, private error correlation, preserved remote facts,
  final argument budgets, failure partial-result budgets, child summary budgets
  and WebP configuration/pixel validation. Add regression cases that reproduce
  the original failures before validating the repaired behavior.
- Reject invalid UTF-8 and unpaired surrogate escapes in JSON values and keys
  before Go decoding or marshaling. A shared standard-library-only internal
  helper covers raw JSON and bounded Go string traversal. Agent ToolCall/raw/
  ParsedArgs, the outer code parameter, native/MCP arguments, effective results,
  schemas, discovery and Store use the appropriate boundary checks. Actual
  native/MCP calls remain zero for invalid IDs; emoji and explicit U+FFFD retain
  their original values. Expose argument_invalid/result_rejected and the
  invalid_unicode machine reason without losing original Go causes.
- Convert Execute and AfterToolCall panics inside the common lifecycle to safe
  typed failures. Run after hooks, close scopes and finish child records; retain
  completed-write facts and original error-valued panic chains. Private panic
  text and unprocessed hook-failure output stay out of default events and JS.
- Correlate Go causes through a private WeakMap and the exact host Error identity
  plus VM-local sequence. Public callId changes, copied/replacement errors,
  prototypes and proxies cannot manufacture a canceled parent or another cause.
- Preserve trusted remote completion facts when a result is accompanied by an
  ordinary Go error. Check child arguments after parser/coercion/hook mutation
  before copies or execution. Bound partial failure output and generated error
  text from preparation, permission, execution, hooks and validators under one
  retained-payload budget. End events use the configured child summary limit.
- Use pure-Go golang.org/x/image/webp v0.46.0 configuration decoding, exact RIFF
  length checks and the existing 64 Mi-pixel limit. Verify its 2026-09-08 release,
  Go1.26 compatibility and GO-2026-5061 fix before adoption; retain the pinned
  QuickJS artifact/source/license bytes. Tidy both module graphs, including
  required x/sys v0.48.0 and the examples' resulting x/* selections; all selected
  changed x/* versions were released in August/September 2026 and require Go1.26.
- On the final native Windows Go1.26.4 snapshot, GOWORK=off and both live-test
  flags disabled: full root/examples ordinary tests, full race suites, vet,
  build and module verification pass. All 21 changed/new Go files pass gofmt
  checks; diff checks and pinned artifact/source/license test digests pass.
  The freshly compiled local MCP example returns 50 open issues and IDs 3/6/9
  in four host calls. Six original repository-external review probes also pass
  after recompilation against these fixes.
- Update package documentation and the existing draft PR. Cross-platform checks
  will run on the pushed repair commit; prior-head CI is not repair evidence.
  No live-provider or UI acceptance, version bump, tag, release or PR merge.

- The first repair commit's CI run 36966156132 passes the Linux repository job
  and Windows/Linux amd64/Linux arm64/macOS arm64 Codemode jobs. macOS Intel
  reaches the 10-minute Go test alarm in the pre-existing host-permit test.
  Its stack shows Run already trying to send its error while the test waits
  forever for host entry: the 40ms startup deadline does not guarantee Invoke
  was entered, and the unbuffered result channel hides that early termination.
- Make the host-permit fixture synchronize on actual host entry and second-call
  admission, then cancel explicitly. Check the occupied global permit, queued
  cancellation and retirement before Close's outstanding report. Every wait is
  bounded; buffered result channels and idempotent cleanup release callbacks on
  failures. Add an expired-startup-deadline case proving zero host dispatch.
  This changes tests only, without runtime timeout or retry-policy changes.
- The compiled native Windows race test executable passes both cases for ten
  iterations. Final root ordinary and full race suites pass again; Codemode vet,
  formatting and diff checks pass. The examples module is unchanged after its
  previously passing full ordinary/race/vet/build checks. Push the fixture repair
  so the final head can run all six remote checks again.

## 2026-10-02: Pi 1.0 Codemode feedback and lazy child contracts

- Follow the exact upstream v1.0.0 behavior reference, not the article's claims.
  Implement the first six approved follow-ups as three buildable review units;
  keep durable branch persistence and model/provider expansion outside scope.
- Add bounded syntax/source diagnostics, allowed-name suggestions, namespace and
  result documentation, shared BM25 search, and effective output budget reserves.
  Explicit safe public errors remain separate from original host Go causes.
- Add generic ResolveChildTools in Agent after approval/permission, validate and
  freeze its leaves, then check permission again. Reject nested containers and
  checkpointed containers; keep MCP and JavaScript out of Agent core.
- Add NewDynamic with source/header validation before discovery, one absolute
  setup/execution deadline, fresh executable bindings and a shared private
  invocation store. No nested suspension recovery or script replay is introduced.
- Make exceptional normalized/long MCP namespace aliases unambiguous with a
  namespace hash. Ordinary short aliases remain unchanged; no legacy shim.
- Reproduce wazero v1.12.0's cold-constructor version-cache race and serialize
  only runtime construction. Preserve parallel compilation/execution and the
  pinned WASM artifact. The cold eight-workflow race regression passes; upstream
  issue 2532/fix 2536 agree with the root cause, but the release lacks the fix.
- Native Windows Go1.26.4 ordinary root/example tests, vet and builds pass with
  GOWORK=off and live-test flags disabled. Focused Agent/sandbox/binding race
  checks pass; final combined full-race evidence belongs to the integration entry.

## 2026-10-02: Managed MCP wire, connection and OAuth boundaries

- Add the standalone mcp package using official SDK v1.8.0. Observe actual
  JSON/SSE/stdio frames, associate concurrent RPC IDs with exact SDK objects,
  reuse cache observations, bound retention, and reject missing raw data.
  Notification invalidation rejects late old responses before SDK cache entry.
- Freeze catalog identity/epoch, connection generation, revision, raw-page digest
  and exact schemas together. Walk SDK pages for TTL and notification freshness.
  Restore structured values with json.Number; reject unsafe numeric schema
  constraints before float conversion, while retaining ordinary decimal schemas.
- Own explicit HTTP/stdio connection attempts, bounded cleanup and identity/policy
  retirement. Windows attaches a suspended hidden process to a kill-on-close Job;
  Unix uses process groups. Tests cover process-tree exit and repeated cleanup.
- Repair Linux process-lifetime assertions after CI exposed inconsistent death
  observations. The old probe could report alive when /proc disappeared after
  kill(0), omitted X/x death states, and probed a bare PID again after termination.
  Bind observations to the captured starttime, classify Z/X/x and ENOENT/ESRCH,
  retain other observation failures and keep a confirmed termination permanent.
  The original random CI failure did not recur in 500 native Linux iterations;
  the exit/reap observation window is reproduced with an actual child process.
  Repaired native Linux targeted race tests pass 100 iterations and full MCP race
  passes three iterations; Windows targeted tests pass 20 iterations, targeted
  race passes three, and full MCP race/vet pass. Darwin/Linux arm64 test packages
  compile. Production cleanup and the three-second death deadline are unchanged.
- Fix a reproduced Windows cross-process CAS failure: CREATE_NEW could return
  AccessDenied during lock-file deletion. Load already held the common lock;
  replace its file-handle lifecycle with an atomic directory lock. Keep bounded
  contention waiting and reject actual permission errors without retry. Retain
  original storage/unlock causes behind safe error text. CAS pressure passes
  500 iterations (2000 child processes); related race checks pass ten iterations,
  and complete MCP ordinary/race tests pass. Explicit crash recovery still belongs
  to the host. Native MCP race contracts join the managed PR's platform matrix.
- Guard tool sends at physical handoff after host permission and token retrieval.
  Count accepted handoffs without claiming socket delivery, preserve trusted SDK
  terminal/input-required facts, and block duplicate sends including OAuth replay.
  Failed connections require explicit reconnect; scripts are never repeated.
- Add explicit host OAuth, token-only tool execution and true version CAS stores.
  Bind credentials to server/URL/identity/issuer/client; persist registration and
  scopes, pin refresh authentication style, retire changed/revoked authorization,
  and reject stale login completion. File storage uses a host-owned private
  directory, exclusive writer lock, synced replacement and explicit crash recovery.
- Keep all existing dependency versions. MCP SDK and wazero are current released
  versions as checked on 2026-10-02. x/oauth2 v0.35.0 is the SDK-selected minimum;
  the upstream is active through v0.37.0 on 2026-08-25. x/sys v0.48.0 was published
  2026-08-31. Existing OAuth/OS dependencies now become direct imports; no new
  framework or unpublished fork. Native Go1.26.4 build/race checks pass.
- Real loopback SDK HTTP, JSON/SSE/stdio, reordered responses, TTL/cache changes,
  OAuth state/issuer/refresh, final permission revocation and identity switches
  pass regression checks. MCP race tests pass for three consecutive iterations;
  full combined root/example race, ordinary, vet and build checks also pass.

## 2026-10-02: Dynamic MCP projection and bounded resources

- Add agent/toolset over host-owned Manager/Sandbox. Direct tools load initially;
  deferred/codemode tools connect lazily and load through bounded shared BM25
  search. Model search excludes already-declared leaves. Hidden leaves are absent
  from schemas/discovery and reject guessed invocation. Catalog publication uses
  one frozen snapshot plus final live-generation/revision checks.
- Keep live selections in bounded opaque host records tied to successful results
  on the exact transcript branch. Restore requires trusted saved identity/epoch;
  recreate executable definitions from the current catalog, never serialized
  executors or a shared SessionID. Source deadlines cover catalog setup and VM.
- Add resource/template list and read tools with explicit pagination cursors,
  scope/permission checks at dispatch and publication, and aggregate output caps.
  Preserve supported images into Codemode; validate image formats/pixels. Export
  arbitrary binary only via an explicit host ArtifactSink with inert generated
  names and scope/server/URI/MIME/hash descriptors. Paths and identities stay
  host-only; private export errors retain safe text and their original Go causes.
- Add examples/mcp-managed: real loopback HTTP SDK server, ordinary Agent runner,
  explicit permissions and deterministic model fixture. The compiled executable
  produces one bounded JSON summary: 50 open issues, titles 3/6/9, resource guide
  and hiddenAbsent=true, with three remote tool calls and one resource read.
- Fix the example's bounded shutdown by releasing its owned transport's idle
  connections after Manager cleanup. Synchronized eight-workflow tests reproduce
  the previous StateNew connection timeout and pass without larger timeouts.
- Native Windows Go1.26.4 final root/examples full ordinary and full race suites,
  vet, build and module verification pass, with GOWORK=off and both live flags off.
  All 50 changed/new Go files pass normalized gofmt checks; diff checks pass.
  Both separately compiled MCP examples execute successfully. The first two
  committed trees independently pass root/example test compilation, vet and build.
- Extend CI to native Windows amd64, Linux amd64/arm64, macOS amd64/arm64 MCP/race
  contracts and both compiled examples; allow stacked MCP PR base branches. Remote
  checks will report against pushed heads. Do not claim native Unix execution
  from Windows cross-compilation or count local checks as remote CI results.
- Update package/root documentation and the six-item acceptance table. No live
  model-provider call, frontend UI acceptance, durable branch store, version bump,
  tag, release or automatic PR merge. Review units are ordered by dependency.

## 2026-10-02: Resource directory identity and filesystem error repairs

- Initial PR18 CI on Windows/macOS exposes a test that compares directory strings
  after the implementation resolves aliases. Reproduce it on Windows by supplying
  an existing absolute directory with a trailing dot component. Compare actual
  filesystem identity with os.SameFile instead; keep filename, byte/hash, scope
  binding and private-path projection checks, including the resolved directory.
- Preserve FileArtifactStore root/open/write/sync/close causes with Go wrapping,
  include cleanup close/removal failures, and use io.ErrShortWrite explicitly.
  Original filesystem errors stay host-visible while safe Agent failures retain
  the completed remote read facts. Regressions prove os.ErrNotExist/os.ErrClosed
  identity and public redaction; the old missing-root behavior fails the test.
- Native Windows resource full race tests pass ten iterations; examples ordinary
  tests, vet and build pass. The root ordinary rerun separately exposes an
  intermittent cross-process credential-store CAS failure under investigation
  for the managed-connection review unit. No production path normalization or
  containment limit is weakened to make the directory assertion pass.

## 2026-10-02: Review remediation for MCP PR16, PR17 and PR18

- Apply valid source-header output caps before every post-parse pre-VM return.
  Replace the unreleased child-resolver return with ChildToolResolution, carrying
  one absolute deadline through catalog setup, permission rechecks, execution,
  child calls and after hooks. Keep MCP/JavaScript outside the Agent core.
- Bind Toolset exposure to the actual connection configuration, not an earlier
  Manager enumeration. Check the captured catalog at entry and at the physical
  HTTP/stdio handoff, including after waiting for approval and with no host hook.
  Preserve typed rejection reasons while transport facts remain authoritative.
- Serialize final credential CAS with epoch replacement; cancel old dispatch
  before CAS, then retire actual SDK sessions outside the lock, including on
  failed publication. Keep host callbacks/network login outside Manager locks.
  Persist a refresh claim before its POST so ambiguity/cancellation survives
  reconstruction and concurrent instances; successful refresh advances twice.
- Persist the SDK-validated resource indicator and registered DCR auth style.
  Preserve private authentication/storage causes under safe error text, including
  nonzero published CAS versions followed by cleanup errors. Resource is required
  in this unreleased credential structure: old development records require a
  host CAS tombstone before explicit login, without an inferred migration.
- Observe actual SDK-session/stdio-owner exit, reject old cached catalogs and
  require explicit reconnect. Drain stderr independently of exec.Cmd.Wait so
  inherited handles cannot conceal owner exit; retain exit/cleanup causes.
  Record ordinary successful SDK list responses as completed even when the raw
  snapshot is subsequently rejected by local invalidation.
- Correct Unix ownership to the assigned process group. Trusted servers must
  not escape it with setsid/setpgid/daemonization; those servers require host
  containment. Windows retains Job Object ownership. Real Linux tests prove this
  boundary and independently reclaim the deliberately detached fixture; they
  do not claim the Unix launcher can contain escaped descendants.
- Root and examples full ordinary/race suites, vet, build and module verification
  pass on Windows Go1.26.4, with GOWORK=off and both live flags off. The newly
  compiled managed example produces 50 open issues, titles 3/6/9, resource guide
  and hiddenAbsent=true. Process regressions pass three focused Windows race
  iterations; the complete MCP test binary also passes on native WSL2 Linux.
  All changed/new Go files pass formatting checks. No dependency/WASM upgrade,
  live-provider request, UI acceptance, release, tag or automatic merge.

## 2026-10-02: Second review fixes for MCP PR16, PR17 and PR18

- Bound dynamic pre-VM directory, invalid-catalog and final-permission failures
  with the effective source/configured diagnostic budget. Preserve private Go
  causes, failure classification and zero-dispatch facts, including resolver
  panic and cancellation. Replace the unreleased SourceLimits tuple with
  SourceLimits{Timeout, OutputBytes}; the generic child resolution contract adds
  FailureTextLimitBytes without introducing MCP/JavaScript into the Agent core.
- Fence terminal OAuth publication with synchronous connection stale/cancel
  before any refreshed token is visible. Keep external callbacks reentrant and
  lock-free, SDK Close asynchronous, and durable refresh claims unchanged.
  Separate mixed registration configuration keys from the SDK-resolved client;
  persist and restore actual CIMD fallback clients and authentication methods
  without re-registering or changing identity when AS capabilities change.
  Earlier mixed-strategy development keys require explicit login under the new
  derived key; no guessed migration or compatibility wrapper is introduced.
- Retain unsent RPC ID reservations through approval, and replace the maximum
  retired-ID watermark with bounded exact numeric ranges. Delayed requests
  remain valid, while actual replay and responses to unsent slots stay rejected.
  Each MaxTombstones bound applies to recent IDs and compact ranges separately;
  range/string exhaustion fails closed instead of losing replay protection.
- Return real unsent stdio rejection errors while cancelling only the logical
  SDK child context. Clear the unsent frame so later and concurrent calls on
  the same session work; partial/physical write failures remain terminal, with
  no fabricated send success, retry or automatic reconnect.
- Revalidate search identity, connection generation and catalog after final
  approval and before selection publication. Server/tool hiding and directory
  notifications reject old metadata without consuming the selection budget;
  fresh searches retain transcript-branch isolation.
- Root-cause macOS reconnect EPERM in XNU's zombie-only group signal handling.
  Inspect the exact process group only after EPERM; exclusively zombie/absent
  members mean cleanup is complete, while live members and inspection failures
  preserve the error. Add a native Darwin zombie-group regression and retain
  the existing supported descendant and reconnect contracts.
- Preserve the first physical stdio write cause before the SDK closes the
  transport. Reader-side close errors retain that cause and do not cancel the
  logical context, so fatal IO still retires the session instead of being
  mistaken for an unsent denial. A controlled real-SDK close ordering reproduces
  the lost-cause failure on both zero-byte and partial writes without scheduler
  retries; original call and session errors must retain the physical cause.
- Permanent regressions reproduce the reviewed OAuth defects on the old
  implementation and pass on the repair. After the final IO-cause correction,
  root/examples full ordinary/race suites, vet, build, module verification,
  formatting and diff checks pass on Windows Go1.26.4. The new PR17 parent also
  independently passes all-package ordinary tests, MCP race, vet and build.
  Native WSL2 Linux passes the complete freshly compiled MCP binary, controlled
  physical-write regressions 100 times, and all wire tests three times. Native
  macOS ARM/Intel CI passed MCP race and process/reconnect regressions on the
  first repaired PR17 head, confirming the Darwin cleanup fix; the final branches
  use the existing five-platform CI matrix. Newly compiled local examples return
  50 open issues, titles 3/6/9, the guide and hiddenAbsent=true. No dependency/WASM
  upgrade, UI/live-provider acceptance, release, tag or merge is performed.
  Keep all three existing PRs layered.

## 2026-10-02: Final review repairs for MCP delivery

- Return conservative host/RunOptions diagnostic bounds even when source options
  are invalid, and carry them through dynamic child resolution before returning
  the error. No directory or VM runs for rejected source. Regress malformed,
  invalid and oversized source through both RunToolCall and the next model
  request, including an eight-byte host ceiling and a one-token option.
- Share only the pinned QuickJS compilation cache for the process lifetime;
  serialize cold compilation, while runtime imports, memory limits, VM state,
  cancellation and Close remain independent. The macOS Intel CI timeout occurred
  after ten cumulative minutes in the codemodetool package, with its stack in
  repeated WASM compilation. Do not raise timeouts or weaken assertions. A local
  five-creation benchmark, including the initial cold compile, changes from
  257 ms/op to 56 ms/op; warmed creation is about 9 ms/op. Runtime isolation,
  active-script cancellation, concurrent creation and linear memory caps pass
  repeated Windows race tests.
- Preserve the OAuth authorization endpoint's fixed query parameters, including
  encoded, empty and repeated values, while requiring an unambiguous SDK-owned
  authorization-code/PKCE query. Reject fixed collisions and duplicated OAuth
  parameters before the host callback or token exchange. Real SDK control cases
  that failed on the old wrapper now pass; no dependency or public API change.
- Retain a POST SSE body's original non-EOF IO error in its own RPC slot before
  the SDK replaces it with a generic termination error. Track whether that
  body's matching result/error has arrived, so normal post-response cancellation
  and drain cannot overwrite a completed RPC. GET/EOF handling keeps the SDK's
  existing stream semantics. Real SDK/server controls preserve the error chain,
  one actual side effect, concurrent/next calls and completed-response results.
- After every waiting resource approval, recheck the actual scope, connection
  and exposure before publication or ArtifactSink handoff. Rejection withholds
  old text/structured data but retains completed remote-read facts. Regress real
  Agent reads/lists/templates, sink side effects, identity/exposure changes,
  reconnect, ABA and cancellation.
- Capture a Manager configuration snapshot that includes every server slot,
  including cold servers. Revalidate it before publishing the tool directory so
  hidden names cannot survive in resource schemas. Snapshot accessors detach
  configuration; slot replacement detects exposure/rule changes and ABA. An
  in-flight configuration change rejects the old directory; a fresh explicit
  Resolve uses the new policy without replaying any script.
- The completed repair tree passes root/examples full ordinary and race tests,
  vet, build, module verification, changed-Go formatting and diff checks on
  Windows Go1.26.4, with GOWORK=off and live flags off. Newly built local examples
  report 50 open issues, titles 3/6/9, the resource guide and hiddenAbsent=true.
  OAuth and wire targeted race regressions also pass three iterations. Keep the
  existing five-platform CI matrix for native validation of the updated PRs.
  No dependency/WASM upgrade, UI/live-provider check, release, tag or merge.

## 2026-10-02: Merge the MCP stack and prepare v0.12.0

- The user explicitly authorized merging PR16, PR17 and PR18 and publishing a
  version. Merge each exact reviewed head with a merge commit, retargeting the
  next PR to master only after its parent is merged. PR16 merges as 72068cd,
  PR17 as 3f08677 and PR18 as b2d12c7; all reviewed heads remain ancestors.
- Verify the final master tree equals reviewed head 0b895d7. All 12/18/18 PR
  checks succeeded, including the five native platforms and their duplicate
  PR-triggered checks. PR17's macOS Intel codemodetool tests complete in 25.572s.
  Root/examples ordinary and race tests, vet, builds and module checks from the
  completed repair remain applicable to this unchanged implementation.
- Use the already reserved source version 0.12.0, following the latest published
  v0.11.2. The release includes the core transcript/provider updates and restored
  Token Harbor support already on master, the optional MCP adapter, bounded
  Codemode, managed MCP connections/OAuth and dynamic tool/resource projection.
  Release notes must identify the Agent API migration and Go1.26.2 minimum.
- Correct the source-rejection diagnostic and shared compilation-cache docs to
  match the final implementation. These release-preparation changes are prose
  only; no additional dependency or API change is introduced.
- Package the clean release commit as Windows amd64, Linux amd64/arm64 and macOS
  amd64/arm64 CLI archives with README.md and SHA256SUMS.txt. Verify embedded VCS
  identity, executable archive modes, downloaded asset hashes, annotated tag and
  published Go-module resolution before reporting publication complete.

## 2026-10-03: Preserve stateful OAuth reconnect after access-token expiry

- Reproduce PR20's regression: retiring a stateful session with an expired access
  token returned context cancellation from the SDK's DELETE preparation, so
  Manager.Reconnect stopped before establishing its replacement despite a usable
  refresh credential. Both cached-only and persisted-expiry regressions fail on
  the original implementation and pass after the repair.
- Distinguish retirement before any refresh claim or token request with a private
  error type. Connection.Close recognizes only that exact skipped-DELETE outcome
  as normal local teardown. Old sessions never refresh; the replacement refreshes
  an expired persisted credential once, after old-session teardown completes.
- Preserve actual DELETE cancellation, deadlines and transport failures, including
  on repeated Close. Interrupted refreshes retain their durable pending claim and
  require explicit authentication; retired connections still cannot dispatch tools.
- Update the OAuth lifecycle documentation and stateful fixture to check physical
  DELETE attempts and accept rotated access tokens. Focused lifecycle regressions,
  all MCP tests with the race detector, go vet ./mcp, formatting and diff checks
  pass on Windows Go1.26.4. Validation is limited to MCP and local SDK fixtures;
  no dependency or public API change. The user subsequently authorized committing
  this repair and pushing master to GitHub; no release is requested.

## 2026-10-03: Publish v0.12.1 maintenance release

- The user requested a patch release for the fixes since v0.12.0. Advance the
  package version and examples dependency to 0.12.1, including all eight fix/test
  commits in PR19, PR20 and the expired-token reconnect repair on master.
- Release notes cover SDK-aligned wire decoding and cache isolation, result
  validator panic containment, OAuth callback retirement, stable client identity
  through secret rotation, refresh cancellation and stateful reconnect. Document
  the one-time explicit login for old mixed-strategy confidential-client keys.
- Root and examples all-package race tests, vet, module verification and tidy
  checks pass on Windows Go1.26.4 with workspace mode and live tests disabled.
  Tidy initially reported only checkout CRLF in go.sum; normalize those working
  file line endings without changing dependency versions or checksums. The
  implementation at 3517a6c also passed the complete five-platform native CI.
- Publish an annotated v0.12.1 tag and formal GitHub Release from the clean version
  commit, with Windows amd64, Linux amd64/arm64 and macOS amd64/arm64 CLI archives
  plus SHA256SUMS.txt. Verify embedded revisions, Unix executable modes, downloaded
  hashes and public Go-module resolution. No provider live test or API change.

## 2026-10-03: Analyze and order the next Pi 1.0 follow-up

- Compare v0.12.1/master dcdcf9b with exact upstream Pi v1.0.0 a13d35a and screen
  the 25 later commits through a276dabe. Record shipped items 1–6 and the next
  implementation sequence in docs/pi-1-followup.md; point the historical design
  and documentation index at that current plan.
- Identify the actual persistence gaps: invocation-only Codemode state, no
  conditional branch batch in session Storage, repository-local writer claims,
  and no shared finalization boundary for store writes and accepted tool results.
  Reuse lane sequence and existing trusted tool restoration instead of duplicating
  stores, runtime loops or loaded-tool authority. Require crash/unknown-effect
  handling without script replay, and retain the checkpoint restrictions.
- Schedule narrow applicability regressions for the existing Codex callback-bind
  fallback and the missing capacity-error phrase before the storage -> Codemode
  state -> tool-selection/compaction sequence. These are source-grounded candidate
  defects, not newly reproduced failures. Separate grammar from dynamic tool
  anchoring; defer broader OAuth, images, classifiers and interactive continuation
  behind concrete host/provider requirements.
- Recheck current CI evidence and MCP SDK/wazero/x/sys maintenance. No dependency
  change, source-code change, test execution, live provider call or UI acceptance
  is part of this planning update. Validate document links, plan consistency and
  git diff whitespace; do not create implementation chats or publish changes.

## 2026-10-03: Implement Pi 1.0 first-round follow-up (N0a/N0b/N1a–N1c)

- Baseline: master dcdcf9b740190f20ace5d8bbad7a9670fe2eafd1 / v0.12.1.
  Execute the user's approved first round; preserve the earlier planning edits.
  No dependency/version update, commit, push, tag or release.
- Reproduce callback-bind/cancellation and capacity classification failures before
  fixing them. Codex login stops before URL/browser presentation when binding
  fails, retains the network cause, and never prompts after cancellation.
  Verify loopback callback, ordinary manual code, mismatched state, cancellation
  before login/on auth/while waiting/during prompting. Capacity errors use the
  existing retry budget only before output; zero-retry and quota rules remain.
- Add Storage.ReadBranch/CompareAppend with session/lane/Seq/head CAS and one
  physical JSONL v2 batch. Preserve unrelated-lane commits and reject head ABA.
  Writable handles lock the actual file before replay/repair, using existing
  x/sys (Windows reserved byte lock / Unix flock). Failed writes poison the
  handle. Version 1 is rejected, never silently migrated. The Storage interface
  and JSONL header change are intentional API/format breaks.
- Add the generic Agent RunJournal and sequential top-level ToolState capability.
  Agent imports no session/MCP/Codemode implementation. Session.PrepareRun owns
  canonical transcript and exact-version commits while invoking the existing
  Runner. Save tool intent before dispatch; atomically save final results,
  runtime-owned child facts and accepted state after parent hooks/validation.
  Canceled finalization records failure rather than success with discarded state.
  Failed commit stops the next model turn; Wait retains observed results.
- Codemode durable mode requires an explicit host StateNamespace, restores a
  disposable bounded store and stages only data. Versioned envelopes preserve
  original JSON value lexemes, including escaped Unicode/HTML and Number limits.
  Retain invocation-only behavior when no journal is installed. Check identity
  and auth epoch on every load/commit, including reads from accepted batch state.
- Restore from the actual branch, outside compaction's model window. Fork/move
  remains isolated; a fresh host provenance token drives existing toolset
  restoration, which rebuilds current executors and honors hidden/revoked rules.
  A pending intent returns ErrInterrupted; no retry, automatic script replay,
  JS stack restoration or expanded checkpoint support is introduced.
- Expand examples/mcp-managed to save/compact then resume in a second process,
  using a fresh MCP connection, saved small JSON, restored selection and a
  reauthorized resource reference. Default mode uses a temporary session.
  Update package/example docs and the current follow-up plan.
- Local verification (Windows amd64, Go 1.26.4, GOWORK=off): root and examples
  full tests; race for agent/... (including session/checkpoint/toolset),
  codemode/..., internal/cli and pkg/pigo; managed-example race including the
  separate-process save/resume test; root/examples vet, build and module verify.
  Focused checks were repeated after final state-envelope/cancellation fixes.
- Process tests cover writer aliases/competing handles/process death, batch
  failure before write/partial/no-newline/flush/sync/applied, and death after a
  side effect but before finalization. Hook/validator/cancel/sync failure tests
  retain child facts without committing rejected state. Full root and examples
  module files/checksums are unchanged.
- Linux amd64/arm64 and macOS amd64/arm64 session/Codemode packages cross-compile.
  Extend the existing five-native-platform CI matrix with session race/fault
  tests and the managed restart regression; it has NOT run for this unpushed
  working tree. Local process tests do not simulate power loss. No live model
  provider request, OAuth browser UI or computer-use acceptance was performed.

## 2026-10-03: Review and preserve the existing local first-round work

- Review the existing 26 tracked changes and 11 new files against dcdcf9b in
  an independent clone on codex/mcp-local-review-20261003. Verify all source
  file hashes before and after copying; leave the original development tree
  untouched because other Codex processes may still be active. The implementation
  above predates this review; this pass adds focused corrections and regression
  evidence, not a replacement implementation.
- Reproduce and fix a journal prefix conflict when a later run first introduces
  a system prompt or static tools after plain conversation. Journaled initialization
  now appends the system declaration; ordinary runtime initialization is unchanged.
- Reproduce and fix cancellation inside the OAuth fallback-presentation callback:
  check cancellation before entering the manual prompt. Add a complete JSONL v1
  fixture and verify rejected headers leave the original bytes untouched.
- Reproduce all four findings from the automated full review, then fix the
  ownership boundaries: persist the basic child ledger outside message JSON;
  enforce state limits after JSON escaping; finalize aborted assistant/tool
  pairs despite cancellation (also at stream completion); and validate batch
  duplicates/parent links using the normalized IDs that storage applies.
  Exercise rejected and successful calls after JSONL close/reopen, per-value
  and total escaped-state limits, and both memory and JSONL transaction stores.
  Optional child output/error details remain excluded from durable runtime records.
- Follow-up review adds regressions for gated cancellation, including a suspended
  sibling, assistant-ended Continue with newly introduced system context, and
  separately invalid UTF-8 tool/namespace strings whose concatenation is valid.
  Settle canceled gated calls without dispatch, validate the original Continue
  tail, and check both state-key strings independently before committing.
- The final targeted review identified approval waits that return cancellation
  as a gate error. Reproduce the failure in sequential and parallel execution,
  then settle that journaled preflight through rejected outcomes as well. Keep
  the existing unjournaled gate-error/cancellation behavior. Per the user's
  closeout instruction, validate this last correction with tests and direct
  control-flow review instead of starting another automated review process.
- Verify root/examples full tests, vet, build and module integrity on Windows amd64
  with Go 1.26.4. Run race tests for agent/..., codemode/..., mcp, internal/cli and
  pkg/pigo, plus the managed example's separate-process restoration. Repeat the
  affected agent and CLI race tests after the fixes. Compile and run both MCP
  executables, including explicit managed save/resume processes.
- Keep dependency and release versions unchanged. Check changed paths and added
  content for credentials, private keys, personal home paths and unrelated files.
  User authorization covers focused commits and pushing this independent branch;
  it does not include merging or publishing a release. Native multi-platform CI
  must be checked against the pushed HEAD. No live provider or OAuth UI test.

## 2026-10-03: Final review of PR #21 before merge and v0.13.0

- Fetch remote master/tags and confirm #21 at 5d6452104df61276a84281094dd137b45437effd
  is the only open PR; #19/#20 are already in v0.12.1. Preserve the older dirty
  checkout in the named before-pr21-update-20261003-first-round-local-backup
  stash, then review the exact remote implementation on a local release branch.
  The user now explicitly authorizes updating, fixing, merging and publishing.
- Reproduce one remaining journal failure: a non-cancellation approval service
  error leaves the whole batch unexecuted but without matching tool results,
  so the next PrepareRun rejects the session as interrupted. Four regressions
  fail before repair (sequential/parallel, prior allow/suspend decisions).
- On journaled preflight failure, stop requesting approvals, reject every call
  as not-started/not-dispatched, preserve the original error for Wait and commit
  the complete failed turn. Do not dispatch previously allowed siblings, replay
  scripts or change ordinary unjournaled gate-error behavior.
- Root/examples all-package race tests, vet, builds and module verification pass
  on the reviewed baseline. Agent/session/checkpoint/Codemode race tests pass
  after this repair. Check the repaired exact HEAD's five-platform native CI
  before merging; the previous PR CI cannot certify this new correction.
- Prepare v0.13.0 as a minor release because session Storage and JSONL v2 change
  the public contract. Keep dependencies and live-provider/UI testing unchanged.

## 2026-10-03: Merge PR #21 and prepare v0.13.0

- Merge the repaired PR head 992c767534ef51fbac5db3b211de5b6650653cfa only after
  all six jobs pass in both PR CI run 37108407584 and push run 37108404659.
  Native Windows amd64, Linux amd64/arm64 and macOS amd64/arm64 cover the new
  session fault/lock tests, Codemode/MCP race and managed process restart.
- Fast-forward local master to merge 1ad122443b98381681422b5ca6ff31cbba0cdf7c.
  Retain the named pre-update stash as a recovery copy. Bump pigo.Version and
  the examples module requirement to v0.13.0; no third-party dependency changes.
  Update the follow-up table to record N0a/N0b/N1a-N1c as merged and verified.
- Root/examples module verification and tidy checks pass. Windows checkout
  CRLF in go.sum was normalized only while checking tidy, then restored after
  confirming checksum contents match HEAD. Repeat focused version/CLI tests
  and example compilation for release preparation; final master CI remains
  a publication gate for the exact release commit.
- Publish an annotated v0.13.0 tag and formal GitHub Release from a clean source
  commit, with five CGO-disabled CLI archives and SHA256SUMS.txt. Require matching
  embedded source revisions, clean-tree build flags, archive members, Unix
  executable modes and Windows CLI version; verify uploaded downloads before
  closeout. Keep release evidence with the ignored local dist artifacts.
- Release notes explicitly identify the Storage API and JSONL v2 break, absence
  of automatic history migration, and host reconciliation for interrupted tool
  effects. No live provider request, OAuth UI or power-loss acceptance is claimed.

## 2026-10-03: N2 native custom inputs, first checkpoint

- Fetch confirms `origin/master` remains `6ab184a8e411644206a83cba0a68a8328d18b536`
  (v0.13.0), including PR #21; no newer implementation is duplicated. Root and
  Agent instructions were read. This checkout has no `.agents/skills` directory.
- Add opt-in text/grammar sampling with explicit prefer/require policy, exact
  model-only capabilities, pre-request rejection/fallback and single-string
  argument mapping. Only OpenAI `gpt-6-astra` is enabled from current official
  examples; Codex and sibling IDs remain unknown. Sources: `docs/native-tools.md`.
- Responses custom declaration, delta/done/terminal, ctc IDs and replay are wired
  through SSE and the shared Codex WebSocket codec; Agent/Codemode keep their
  object arguments. Bounded input, completion consistency and identity checks
  reject unsafe partial streams. Metadata is cloned and retained in transcripts.
- Go 1.26.2 on cloud Linux: existing pigo and Agent tests pass. New native
  capability, fallback, replay, cancellation, malformed stream and resource
  tests pass, including 21 cases across all three local transports. A public Go
  proxy 403 for the pinned encoding module was resolved by direct source fetch
  of the same version; no dependency version changed. Full validation and the
  separate review pass are still pending at this checkpoint.

## 2026-10-03: N2 execution, replay and local validation checkpoint

- Add eight actual Agent/Codemode loopback scenarios: native execution and next
  request replay, leaf failure, partial stream, cancellation, source limit,
  ordinary function compatibility, unsupported-model fallback and dynamic
  Codemode binding. Session snapshots detach the added sampling metadata.
- Separate diff review found index rebinding and a native declaration accepting
  function output. New regressions failed on all three transports before repair;
  calls now retain their index and cannot change their declared wire type.
  Reject unknown namespaces and invalid Unicode instead of changing code while
  decoding. Ordinary function calls retain their existing path.
- A new serialization round-trip regression failed because the dedicated pigo
  Context codec omitted sampling. Fix all top-level and system-message encoder
  and decoder paths; the regression now passes. Require-mode tests additionally
  prove zero authorization, payload-hook and HTTP calls on unsupported models.
- Local Linux Go 1.26.2: root and examples `go test -count=1 -race ./...`,
  `go vet ./...`, `go build ./...`, `go mod verify` and `go mod tidy -diff` pass.
  After the serialization/namespace corrections, pigo, Agent, Codemode adapter
  and session race tests pass again; affected vet/root build pass. Compiled
  `mcp-codemode` and `mcp-managed` local fixtures both run successfully.
- Only synthetic local provider fixtures ran. Dependency versions, release
  metadata and downstream pins are unchanged. Independent second-reviewer
  acceptance and the draft PR's native CI remain separate gates; N3 has not
  started and does not share this implementation branch.

- Final retry review reproduced malformed terminal custom output named
  `model is at capacity` causing three Responses SSE requests/four Codex SSE
  requests. Record custom output before validation and close the pre-output
  retry window; both now make one request. Declaration/history encoders and
  decoder also consume one resolved mapping, with a catalog-refresh regression
  ensuring new requests observe revoked capability without changing an already
  selected representation. Draft PR: https://github.com/Icatme/pi-go/pull/22.
- After those final retry/mapping changes, root and examples full race, vet and
  build checks pass again. The earlier draft head `63ed143` passed all six CI
  jobs in run 37119336354, including five native platforms; the new commit must
  receive its own CI result before that evidence is treated as final.

## 2026-10-03: N3 design checkpoint after N2 acceptance

- N2 exact head `28f7ade22d1080fa892321ed686e752441664ee4` passed independent
  cloud review with no confirmed findings and all six jobs in CI run
  37119799205. PR #22 remains unmerged. Remote master is still `6ab184a8`.
- Create `codex/n3-tool-anchors` from that head. Select only the Responses
  `additional_tools` protocol and exact OpenAI `gpt-6-astra` model, with official
  sources and replay/fallback boundaries in `dynamic-tool-anchors.md`.
- Reuse system-message tool changes and the existing Agent resolver. Anchor
  additions only; removal/redefinition, unsupported models or unsupported
  native additions fold to the current tool list before dispatch. Prefix
  stability is a serialization property, not measured provider-cache behavior.
- This checkpoint changes documentation only. N3 implementation and validation
  are pending. No live provider calls, dependency or release changes.

## 2026-10-03: N3 implementation checkpoint

- Add exact model-only ToolAdditions capability and additive-only Responses
  request planning. Initial declarations and input prefixes remain stable;
  deletions/redeclarations, unsupported targets, dynamic native custom tools and
  native resource bounds fold to the current list before sending.
- Carry namespace replay metadata through pigo, Agent, JSON, cloning and pending
  call binding. Only anchored requests enable the new namespace checks; other
  Responses/Codex function paths retain their prior behavior. Foreign namespaces
  and changed namespace/name identities fail, including conflicting terminal
  items. Malformed anchored output cannot reopen the retry window.
- A focused replay test first failed on dropped namespace metadata. A loopback
  test also reproduced foreign namespaces being accepted as a local short name.
  Both now pass. Real Agent execution additionally reproduced existing empty
  argument objects being cloned into null; preserve empty pigo maps so no-argument
  functions still reach their existing object-schema validator as objects.
- Focused pigo/Agent tests pass, including five actual Agent resolver/execution/
  restoration scenarios and seven stream/HTTP boundary scenarios. Dynamic
  native-model history plus previous_response_id fails before payload/auth/HTTP;
  server-side tool revocation is not guessed. Full root/examples checks and
  independent review are the next gates.
- Existing Actions filters do not cover a PR based on codex/n2-native-grammar
  or pushes to this N3 branch. CI is not claimed; the workflow is unchanged.

## 2026-10-03: N3 draft and local validation handoff

- Draft PR #23 targets codex/n2-native-grammar, exact N2 base 28f7ade, and carries
  only the N3 delta. Independent N3 review is pending; no PR is merged.
- Root and examples full `go test -count=1 -race ./...`, `go vet ./...`,
  `go build ./...`, `go mod verify` and `go mod tidy -diff` passed on cloud Linux
  Go 1.26.2 with live tests disabled. Module files remain unchanged.
- Final diff review reproduced a changed terminal call_id under the same item
  ID being treated as a second invocation. Reject item/call identity reuse in
  anchored responses and bound generated function calls to 128. Both added
  regressions first failed, then passed; pigo and Agent full race/vet and root
  build passed again after the fix. Nine stream/HTTP cases now cover the native
  boundary. Dropping incompatible namespace metadata also drops its provider
  item ID; affected native/custom/sampling race cases, vet and root build pass.
- Actions API confirms no PR workflow runs for the pushed implementation head;
  existing base/push filters explain the absence. Native multi-platform CI and
  live-provider/cache acceptance are not claimed. Final scope and evidence are
  recorded in dynamic-tool-anchors.md.

## 2026-10-03: N3 independent-review P2 repair

- Reproduce the review finding at exact head ca890265: explicitly disabling
  SupportsMidConvoSystemMessages returns from tool planning before setting the
  exact native model's full-history requirement. Add/remove/redefine and
  remove-and-replace histories incorrectly accept previous_response_id; four
  new cases failed and reached a fake HTTP transport once each.
- Determine the registered native capability and dynamic-history requirement
  before selecting folded system-message fallback. The eight true/false flag
  matrix cases now reject stateful dynamic replay before payload/HTTP, while
  stateless folded requests and static-tool previous-response replay remain
  valid. A registered local authorization fixture additionally proves zero
  authorization, payload and HTTP calls on rejection.
- Focused regressions and full pigo/Agent race tests pass. Root vet/build and
  examples full race/vet/build also pass after this correction. No real provider
  call, merge or release occurred; the repaired head awaits independent recheck.

## 2026-10-03: v1.0.1 focused compatibility follow-up

- Fresh remote master is c29b4d502abb4ceb98c464db9918e0b8f7263615: N2/N3 are
  merged via #22/#23 after independent review, and post-merge CI run 37126745895
  passed all six jobs. No open PR or newer competing implementation was found.
- Upstream latest stable is v1.0.1 at a7229ddc21810d6245105978033b7df645ecc2f7.
  Compare its actual source with Go instead of redoing journal, branches,
  grammar, additional_tools, capacity retries or Codemode output limits.
- Prioritize the existing IsContextOverflow host API's missing gateway error
  forms; initially list HTTP error-body bounds for follow-up, then withdraw
  that candidate after the complete transport audit recorded below.
  Four narrowly scoped expressions cover LiteLLM/OpenAI-compatible maximum
  context lengths, Poolside, Together and DS4. Do not add automatic compaction,
  retries, credentials, models or dependencies. Qwen's input-range message is
  ambiguous with empty input and is intentionally not classified as overflow.
- Before repair, all seven new explicit-error examples and fourteen local HTTP
  Completions/Responses cases failed. Regressions also preserve case-insensitive
  matching, rate/throttle exclusions, error-only classification and rejection
  of unrelated or ambiguous text. No live provider request is used.
- Focused overflow race tests and root/examples full `go test -count=1 -race
  ./...`, `go vet ./...`, `go build ./...`, `go mod verify` and `go mod tidy
  -diff` passed on cloud Linux Go 1.26.2. No module file changed. Independent
  read-only review found no correctness or regression issue and separately
  passed the focused race tests and diff check. Push/PR CI is recorded on the
  draft PR; no native-platform or live-provider result is inferred from local
  Linux tests. No release, merge or downstream dependency change is authorized
  in this follow-up.

## 2026-10-03: shared HTTP error-body candidate closed after audit

- The proposed resource defect is not present. `HTTPStreamClient.postStream`
  first calls `providerHTTPClient`; `Stream` and `StreamSimple` also install
  that transport before provider dispatch. The shared path covers direct
  PostStream consumers, OpenAI-compatible Completions and Codex SSE; public
  Complete entry points and the Responses SDK are already tested as bounded.
- `providerHTTPTransport.RoundTrip` reads at most the configured limit plus one,
  defaults to 64 KiB, closes the source and replays only a bounded prefix.
  Existing wrapped clients retain their host-configured policy. Redirect bodies
  remain lazy and bounded. Downstream `io.ReadAll` does not imply an unbounded
  upstream read here; the earlier candidate missed this layer.
- Existing HTTP/shared-stream/SDK/redirect race tests pass, including source
  byte counts and Close, truncation metadata, original read failures,
  cancellation, connection reuse and untouched successful streams. A temporary
  local overlay additionally exercises the shared PostStream entry directly:
  default retains 65536 bytes after reading 65537; an explicit 32-byte policy
  retains 32 after reading 33; both close the original body and make one request.
  A synthetic tail beyond the limit never reaches the reported error.
- Observation identifiers reject overlong or invalid characters. Raw error text
  and error chains intentionally retain provider content; this is not a promise
  of automatic body redaction. All fixtures are synthetic and local.
- Read-error preservation is verified at the transport/SDK boundary; the shared
  PostStream parser still discards the error returned while reading that bounded
  body. This audit does not claim universal end-to-end error-chain preservation.
- Withdraw the candidate and correct the plan in PR #24. No additional runtime
  implementation or separate feature PR is needed. Independent read-only audit
  found no relevant bound bypass, reviewed the corrected documentation and
  passed `git diff --check`.

## 2026-10-04: preserve dynamic declarations after failed-history filtering

- Fixed the reviewed Responses regression where an error/aborted assistant at
  the beginning of history was filtered out, moving a later system declaration
  to index zero. The tool plan treated it as dynamic while the encoder treated
  it as initial, dropping the tool from both declaration locations.
- Record initial-system identity after protocol-specific system folding and
  before message transformation. Use that identity for tool anchoring, initial
  prompt exclusion and system-update rendering. This also preserves later
  section updates on Responses and Codex when failed history is removed.
- Added public CompleteSimple loopback request regressions for error/aborted
  history, normal completion and genuine initial tools. Assert the declaration
  occurs once before its user message and preserves namespace/item-ID replay.
  Separate Responses/Codex cases cover section update and removal semantics.
  The affected cases failed before the fix and pass after it.
- Focused anchor/system regressions, root `go test -race ./... -count=1`,
  `go vet ./...` and independent read-only review passed on Windows Go 1.26.4.
  No live provider call, dependency change, commit or push was made.


## 2026-10-04: Responses request context preparation (stage 1)

- Isolated worktree: `C:/Users/icatm/.codex/worktrees/responses-context-stage1/pi-go`,
  branch `codex/responses-context-stage1`, base/HEAD
  `03237e67c284f9d4d8ef55478e5a95f7524da7c5`; local uncommitted review only.
- Prerequisite: precisely transplanted only the existing `hadInitialSystem` fix
  and its two regressions from the dirty `V:/gitdownload/pi-go` workspace owned
  by chat `01a10555-6b07-73b3-bbe6-3c2db33672af`. Its worklog was not copied.
  Preserve this prerequisite separately from the behavior-preserving refactor.
  Original three dirty files were verified byte-for-byte unchanged.
- The builders previously repeated context normalization, while tool planning
  needs pre-folding system updates and wire encoding needs resolved history.
  Responses now normalizes once, plans tools before ResolveTranscript, then
  sends the resolved transcript to the converter. Codex normalizes once, uses
  that transcript for current tools, and shares one resolved transcript between
  instructions and input. The converter still records initial-system identity
  before TransformMessages filters failed history.
- Added no fields, public API, compatibility wrapper, dependencies or generalized
  preparation pipeline. Capability lookup and hook/auth ordering are unchanged.
  Updated private converter/plan test callers; no agent runtime source changes.
- New `TestResponsesRequestContextStages` covers 16 combinations of Responses/
  Codex, native/collapsed systems, no initial system/tools-only initial system,
  and error/aborted history, including declaration order and caller immutability.
  It passes on both this refactor and a read-only overlay of the original
  implementation with the prerequisite fix, proving existing wire behavior.
- Validation passed on Windows Go 1.26.4 with `GOWORK=off`:
  - `go test ./pkg/pigo -run 'TestResponses(ToolAnchors|SystemUpdatesSurvive|ToolAnchorPlan)' -count=1` before refactoring.
  - `go test ./pkg/pigo -run '^(TestResponsesToolAnchor.*|TestResponsesSystemUpdatesSurviveFailedHistoryFiltering|TestResponsesAnchoredFunctionStreamBoundaries|TestTranscriptOpenAIRequestNativeAndCollapsedSystems|TestToolSampling.*|TestConvertOpenAICodexMessages.*|TestCompleteSimpleOpenAICodex(BuildsRequestAndParsesText|NormalizesForeignToolCallIDsInRequest|PassesPreviousResponseID|OmitsEmptyPreviousResponseID)|TestResponsesCustomReplayAndFunctionFallback|TestOpenAIResponsesPreservesTerminalReasoningReplayFields)$' -count=1 -timeout=120s`.
  - `go build ./...`, `go vet ./pkg/pigo`, and `PIGO_LIVE_TEST=0 go test ./... -count=1 -timeout=120s`.
  - `go test ./pkg/pigo -run '^TestResponsesRequestContextStages$' -count=1`, also with `-overlay C:/Users/icatm/AppData/Local/Temp/pi-go-responses-context-stage1-original-overlay.json`.
  - `git diff --check`; independent read-only review found no actionable issues.
- No live provider, race run, separate examples-module verification or UI check
  this stage. No commit, push, tag, merge or downstream dependency update.
  P2 tool execution finalization remains outside this stage pending coordination.


## 2026-10-04: tool outcome preparation and validation (stage 2)

- Following coordination approval, preserved the reviewed stage-1 tree
  `bc5266daa8efcd9ad3e187f52033fc09d672e4d7` as two local commits:
  `3ab2c632e74856f9b62d574cbe41e576c94733c3` contains only the transplanted
  history-filtering defect fix and its regressions;
  `5a91d8a72f42449f1eab089a9829c43b92aca8b8` contains only the approved
  behavior-preserving Responses context refactor. The latter is the P2 parent.
  The prior worklog's uncommitted status describes the stage-1 review handoff.
- Kept the same isolated worktree and `codex/responses-context-stage1` branch.
  Original `V:/gitdownload/pi-go` stays on `03237e67c284f9d4d8ef55478e5a95f7524da7c5`;
  all three original dirty-file SHA-256 hashes remain unchanged.
- Extracted two private helpers in `agent/tool_lifecycle.go`:
  `toolOutcomeFromExecution` captures executor facts, error classification,
  bounded initial result and pre-hook JSON validation;
  `validateToolOutcome` checks the effective hook result, business failure,
  child output schema and host result validator. They use existing value types.
  This separates result policy from lifecycle coordination without a new state
  container, compatibility wrapper or generic framework.
- Kept permission checks, child scope ownership/close, update admission/wait,
  AfterToolCall, cancellation, state.finish, scope reports and final events in
  executePreparedTool, in their original order. Raw execution success remains
  independent of hook-adjusted success. Textual inlining of both helper bodies
  exactly reproduces the parent executePreparedTool body. Independent read-only
  review found no actionable semantic or aliasing issue; no performance claim.
- Added one behavior regression,
  `TestToolFinalizationRequiresRawAndEffectiveSuccessForState`, using RunToolCall,
  State.Stage and recordJournal: success accepts state; a hook clearing a raw
  business failure cannot accept state; a hook introducing business failure
  also rejects state. All three cases pass both before extraction (parent source
  via read-only Go overlay) and after extraction. No tests mirror the helpers.
- Validation passed on Windows Go 1.26.4 with `GOWORK=off`, `PIGO_LIVE_TEST=0`:
  - Parent baseline `go test ./agent -count=1 -timeout=120s`.
  - `go test ./agent -run '^(TestExecution(OutcomePreservesErrorPartialAndRemoteFacts|HookFailureRedactsRawOutputAndKeepsErrorChain)|TestGenericErrorPreservesTrustedRemoteFacts|TestExplicitResultValidatorRunsAfterHooksForDirectBusinessErrors|TestAfterHookBusinessFailureTracksEffectiveIsError|TestHostChildReportSurvivesParentHookFailure|TestLeafCannotSupplyForgedChildReport|TestExecutorPanic.*|TestAfterHookPanicCompletesChildAndKeepsExecutionFacts|TestResultValidatorPanicReturnsDirectFailureWithExecutionFacts|TestChild(AfterHookIsAuthoritativeAndOutputSchemaChecked|ScopeCloseRetainsActiveFactsAndSuppressesLateEvents|ErrorPartialResultRespectsConfiguredBudget|EndEventRespectsConfiguredSummaryBudget)|TestGeneratedChildFailureTextRespectsResultBudget|TestEngine(ProgressGateSerializesSettlement|IgnoresToolUpdatesAfterExecutionSettles|ToolResultDetailsAreIsolatedAcrossHooksEventsAndTranscript)|TestJournalStateLifetimeRejectionAndRevocation)$' -count=1`.
  - `go test ./agent/session -run '^TestRuntimeFinalizationRejectsStateAndRetainsChildFacts$' -count=1`.
  - `go test ./agent -run '^TestToolFinalizationRequiresRawAndEffectiveSuccessForState$' -count=1`, also against the parent overlay.
  - `go test ./... -count=1 -timeout=120s`, `go build ./...`, `go vet ./agent/...`, `git diff --check`.
- Local review delivery only. No push/tag/merge/release, downstream changes,
  new dependencies, live provider calls, race run, separate examples-module
  verification or UI checks. Stop at the coordination review point.


## 2026-10-04: bump package version to 0.13.1

- Bumped `pkg/pigo/version.go` and the examples module's pi-go requirement from
  0.13.0 to 0.13.1 for the reviewed history-filtering fix and behavior-preserving
  Responses/tool-outcome refactors now merged on master. The examples module's
  existing root-module replace is unchanged; no third-party dependency changed.
- Validation passed with `GOWORK=off`, `PIGO_LIVE_TEST=0`:
  `go test ./internal/cli -count=1 -timeout=90s`; examples module
  `go test ./... -count=1 -timeout=120s`; compiled `./cmd/pigo` and verified its
  `--help` banner is exactly `pigo 0.13.1`; `git diff --check`.
  Reused the previously verified implementation's full root test/build/vet
  evidence; no new live-provider or race validation for this metadata change.
- User authorized committing and pushing master. This change does not create
  a release tag or GitHub Release.

## 2026-10-05: SHA item 6, owned checkpoint approval bindings

- Base: `fad41fb810b54449abb4bc124ed21ecef933b7e5` (merged PR25–27).
  Live approval gates compare owned canonical definition/call identity, raw
  arguments and final parser/hook arguments directly. They no longer serialize
  and SHA-256 the binding envelope on each gate evaluation.
- Keep the public API and v1 checkpoint bytes unchanged. Compute the existing
  digest when persisting a new interrupt and validate it on Load, then carry
  private immutable bindings through decisions and save normalization. Already
  persisted partial decisions contain only the digest, so matching those uses
  the legacy digest fallback; guessing their final hook arguments would be unsafe.
- Retain PR27's post-custom-serialization pending-batch validation. The saved
  approval representation is also compared with its owned binding before that
  binding is reused. No equality or replay checks are removed.
- Regressions cover canonical identity and ownership, a fixed v1 digest vector,
  concurrent single-use owned/legacy approvals, and process restart after partial
  approval followed by hook-argument drift. Existing custom serializer and
  whole-batch reapproval tests remain passing.
- Validation: `go test ./agent/checkpoint`, `go test -race ./agent/checkpoint
  ./agent`, and `go test ./...` passed on Linux/amd64, Go 1.26.2. Independent
  review found no blocking issue and reran checkpoint race tests successfully.
  Live providers and the separate examples module were not run for this change.
- `BenchmarkApprovalGateAllow` was copied unchanged into a detached baseline
  worktree; both test binaries ran with `-test.cpu=1 -test.count=3` and allocations
  enabled on AMD EPYC 9V74. Median baseline → changed: 64-byte arguments,
  9,257 → 7,377 ns/op, 6,328 → 5,832 B/op, 79 → 76 allocs/op; 64-KiB arguments,
  2,590,445 → 1,900,529 ns/op, 1,813,938 → 1,748,130 B/op, 109 → 106 allocs/op.
  Shared-host timing is indicative; canonical argument serialization is retained.
- Implementation checkpoints and draft PR only; no merge or release.

## 2026-10-05: prepare v0.14.0 in the cloud

- Confirm the latest published tag/release is v0.13.0; the source-only 0.13.1
  bump was never tagged. Choose v0.14.0 for the public native-tool sampling and
  dynamic Responses declaration features since the last release, together with
  the reviewed correctness and performance changes through PR #30.
- Update pigo.Version and the examples dependency together; preserve all
  third-party dependency versions. Record capability restrictions, full-history
  requirements, and checkpoint v1 compatibility in the release notes.
- Reuse the implementation baseline's successful six-job CI run 37255985674
  for master 2105613fc327b900998db83df278ab98c5a0a5f1. The final release commit
  must pass the existing CI workflow before publication.
- Follow the existing release process entirely in the cloud: prepare five CLI
  archives and checksums from the clean tested master commit, then publish a new
  annotated tag and formal GitHub Release. Verify downloaded assets before
  closeout. Existing tags and releases must never be overwritten; no new release
  workflow, repository permission or account-access change is included.
- Cloud Go 1.26.2 checks passed for the version change: `go test
  -mod=readonly ./internal/cli -count=1`, and examples all-package tests and vet.
  A blocked proxy zip was retrieved from its official Git source; no dependency
  versions or checksum files changed. The cloud packaging helper receives
  independent review plus syntax and actual archive validation.

## 2026-10-08: Codex identity headers and thinking-specific sampling

- Follow only the two user-selected Pi v1.1.0 behaviors: Codex identity header
  precedence (`0cf65d2bf7cad7a58437a6c8a9172f29dbc43ea7`) and thinking-level
  sampling (`76dfb88f63ce51ff2e3fe2ead4fcf1f65f71f121`). Mistral is excluded.
- Reproduced the old SSE/WebSocket override failures with local HTTP servers.
  Both transports now apply provider defaults before model/caller originator
  and User-Agent headers. Credential-derived authorization/account headers and
  transport headers remain protected. Header merging is case-insensitive and
  does not mutate either input map.
- Added SamplingParams and SamplingParamsByThinkingLevel to the model/options
  surface. OpenAI Completions and Responses merge model defaults, effective pi
  thinking-level overrides, then request keys, over named request fields.
  Preserve explicit zero/null JSON values and isolate cloned maps. Other APIs
  do not apply these maps; no provider, catalog or dependency is added.
- Reproduced missing sampling payload fields and summary-only Responses
  requests lacking medium reasoning. Responses normalization now retains the
  logical pi level; wire translation happens at serialization/validation, so
  aliases and repeated normalization cannot select a different sampling tier.
  Consumers inspecting normalized Responses options now see logical levels,
  rather than mapped provider wire strings. README documents this distinction.
- Existing Responses capability/range validation checks the merged temperature
  and top_p, including request overrides of named fields, before network I/O.
  Tests cover direct/simple entry points, defaults and override precedence,
  disabled reasoning, clamping, wire aliases, summary-only medium, option reuse,
  invalid sampling, non-compatible APIs and cloned configuration isolation.
- Validation passed on Windows with GOWORK=off and PIGO_LIVE_TEST=0:
  root and examples `go test ./... -count=1 -timeout=120s`; focused pkg/pigo
  sampling/header/capability/clone regressions with `-race -count=1`; root
  `go vet ./...`; `git diff --check`. New behavior regressions failed before
  implementation and passed afterward. No live-provider or UI validation.
- Local changes only; no commit, push, tag, release or downstream changes.

## 2026-10-08: review repairs and authorized master push

- User authorized review, fixes and push. Fetched origin/master and integrated
  its 19 intervening commits by fast-forward to 619c07d. Preserved local changes
  in an identified stash during synchronization; the only conflict was the
  worklog, resolved by retaining both dated histories. Keep upstream v0.14.0
  metadata and all unrelated changes intact.
- Reproduced and fixed four review findings with local regressions:
  - A session socket could retain the previous originator/User-Agent after a
    caller override. Include effective identity headers in its cache key;
    equivalent header casing still reuses the connection.
  - NaN in an overridden named temperature/top_p failed base serialization
    before the valid sampling override was applied. Remove shadowed named
    values from the serialization copy, preserving explicit null overrides.
  - Whitespace around a Responses thinking level selected off sampling while
    the wire used high. Trim the logical sampling input like the wire mapper.
  - Sampling maps could replace model/reasoning/tools/stream after capability
    and tool-plan validation. Reject protocol-control fields during request
    serialization, before network I/O, instead of silently dropping them.
    This is an intentional restriction relative to upstream's unrestricted
    Object.assign; provider-specific sampling keys remain supported.
- All four regressions failed before their fixes and now pass. Final Windows
  validation on the synchronized tree passed with GOWORK=off, PIGO_LIVE_TEST=0:
  root and examples `go test ./... -count=1 -timeout=120s`; full provider
  `go test -race ./pkg/pigo -count=1 -timeout=120s`; root/examples `go vet ./...`;
  root `go build ./...`; `git diff --check`. No live-provider calls or UI checks.
- Commit and push only the reviewed header/sampling change and its tests/docs
  to master. No tag, new release, dependency upgrade or Mistral change.

## 2026-10-14: Command Code current model catalog and protocol support

- Refresh the deterministic Command Code catalog to the 89 chat models returned
  by `https://api.commandcode.ai/provider/v1/models` on 2026-10-14. Add the current
  Claude 5.5, GPT-6/6.1, DeepSeek V4.1, MiMo V2.6, Qwen Omni, GLM FlashX,
  Step 5, Mistral Large 4 and free-model entries, with input capabilities,
  selectable reasoning efforts, output limits and estimated token prices.
- Sources: `pi-commandcode-provider` v0.7.7 (published 2026-10-11; generated
  capability data from `command-code` 1.79.2 and pricing verified 2026-10-09),
  plus Gemini 4 Argon and Muse Wonder from official `command-code` 1.82.1
  (published 2026-10-13) and their Command Code model pricing pages. Downloaded
  npm archives were integrity-checked. No new runtime dependency was added.
  Sources remain active; the native Go implementation uses the existing
  Go 1.26 module and HTTP/protocol adapters on Windows.
- Read `supported_endpoints`, prefer Messages/Responses/Chat Completions in that
  order, and exclude non-chat endpoints such as System One. Preserve the chosen
  protocol through model cloning, registry refresh and the Pi-compatible v1
  cache's `api` field. Older caches/manual models without endpoint metadata keep
  the established name-based selection. Invalid explicit protocols fail before
  HTTP; only the existing `403 upgrade_required` response selects generate.
- Keep protocol adaptation in `pkg/pigo`. Command Code Responses uses system
  prompts, omits optional reasoning controls for off, and consumes its
  `response.reasoning.delta` alias without rewriting raw provider observations.
  The shared Responses adapter gains an optional developer-role capability;
  other providers retain their previous default. Agent changes are tests only.
- Include the current context-price tiers. DeepSeek cost estimates deliberately
  remain documented off-peak snapshots, not authoritative live billing prices.
- Regression tests first reproduced missing built-in models, ignored endpoints,
  dropped incremental reasoning, developer-role prompts and off effort on the
  Responses path. Cover the fixes plus image prompts, two-turn tool replay,
  cached-token usage, tier boundaries, cache protocol retention, non-chat
  exclusion, malformed metadata and cloned protocol isolation.
- Validation passed with GOWORK=off and PIGO_LIVE_TEST=0: focused Command Code
  tests in pkg/pigo, agent and internal/cli; root and examples `go test ./...
  -count=1 -timeout=120s`; root `go vet ./...`; focused Command Code/clone/Responses
  compatibility tests with `-race` in pkg/pigo and agent; `git diff --check`.
  Built a temporary Windows CLI and verified public model discovery and an
  isolated cache: 89 models, 11 Messages / 70 Responses / 8 Chat Completions.
- Initial implementation did not include a commit or push. No live inference,
  UI acceptance, tag, release or downstream repository change. Public catalog
  discovery is not live model-generation proof.

### Review and authorized commit/push

- Review reproduced two defects with failing regression tests before fixing
  them. Responses sent unsupported `effort: off` for whitespace-padded off,
  models without reasoning or selectable efforts, and summary-only requests
  whose implicit medium level is unsupported. Resolve summary defaults and
  check the model's effective level before clearing optional reasoning controls.
- The Command Code reasoning-delta alias accepted null, string, negative and
  fractional output indexes as valid thinking content. Validate the advertised
  non-negative integer field before emitting content; preserve other providers'
  event handling. Strengthen the two-turn test to assert the image payload.
- Final validation passed with GOWORK=off and PIGO_LIVE_TEST=0: focused Command
  Code tests; root and examples `go test ./... -count=1 -timeout=120s`; full
  `go test -race ./pkg/pigo ./agent -count=1 -timeout=120s`; root `go vet ./...`
  and `go build ./...`; `git diff --check`. No remaining review findings.
- The user authorized committing and pushing this reviewed change. Fetched
  origin and confirmed master matched the local baseline before committing.
  Scope remains Command Code models/protocols, related tests and documentation;
  no release or live inference was performed.

## 2026-10-14: Command Code live model capability verification

- User requested real inference checks for reasoning, tool calls and image
  input. Built the package test executable with GOWORK=off, then ran only the
  explicitly gated `TestCommandCodeCapabilitiesLive` with selected model IDs.
  Requests use synthetic prompts, a locally generated four-color PNG, and a
  random nonce returned by an in-memory tool. No user documents or credentials
  appear in logged evidence. Each call caps output at 4096 tokens, times out at
  90 seconds, and disables automatic retries.
- Current runtime credentials are identified by the service as the Go plan.
  `/provider/v1/responses` returns 403 `permission_error/upgrade_required`, so
  the existing adapter selects `/alpha/generate`. Messages returns 403
  `permission_error` without the upgrade code and is not broadened into a
  generic permission-error fallback. Public catalog discovery succeeds, but
  no native Messages/Responses inference succeeded with these credentials.
- DeepSeek V4.1 Flash (`deepseek/deepseek-v4.1-flash`, high): all three checks
  passed through generate. Arithmetic returned 423 with 88 nonempty thinking
  deltas; one tool call had the expected name/arguments and consumed the random
  result on the next turn; PNG quadrants returned red,blue,green,yellow.
- Qwen 3.8 Omni Flash (`Qwen/Qwen3.8-Omni-Flash`, xhigh): final probe passed all
  three checks, with 91 nonempty thinking deltas for the arithmetic request and
  correct tool replay/image answer. The first probe requested unsupported high,
  which the generate adapter omitted; it produced a correct numeric answer with
  unwanted prose. Its independent image request also emitted a literal
  `</think>` and duplicate answer. Select a supported effort in the harness and
  retain these observed output-format anomalies; a later pass does not prove
  output stability.
- GPT-6 Luna (`gpt-6-luna`, high): tool call/result replay passed twice. No raw
  reasoning-delta events arrived in either reasoning attempt (one had only
  reasoning-start/end). Arithmetic returned 278 first and 423 on diagnostic
  reproduction. Image recognition twice returned yellow,yellow,green,green
  instead of red,blue,green,yellow. The diagnostic payload checks confirmed the
  requested model/effort and unmodified image bytes. This is a failed live
  validation; no parser filtering or retry was added to hide the result.
- Claude Haiku 5.5 and Gemini 4 Argon remain unverified: the generate endpoint
  explicitly rejects them with MODEL_NOT_IN_PLAN, requiring GOAT+ and Pro+
  respectively. No subscription or billing settings were changed. Official
  https://commandcode.ai/docs/plans/goat#api-support confirms Go lacks Provider
  API access and GOAT includes it; eligible credentials are needed to complete
  native protocol checks.
- Added `pkg/pigo/provider_commandcode_capabilities_live_test.go` with the
  additional PIGO_COMMANDCODE_LIVE_MODELS opt-in, live-catalog lookup, bounded
  requests, protocol/error-shape evidence, input-byte assertions and strict
  output checks. Offline focused Command Code tests, pkg/pigo vet and diff
  whitespace checks pass with PIGO_LIVE_TEST=0. No production code changed;
  this test and work-log update remain local, without a new commit or push.

### GOAT credential follow-up and Luna image diagnosis

- The user supplied `CommadCode_GOAT` in `V:\env\.env`. Read only that entry
  into the test process's canonical COMMAND_CODE_API_KEY environment variable;
  never printed or copied its value into repository files. The new credential
  succeeds directly on `/provider/v1/messages` and `/provider/v1/responses`,
  without the Go-plan generate fallback.
- Claude Haiku 5.5: arithmetic, tool call/result replay and PNG input pass on
  Messages. Adaptive/high reasoning returns a thinking block and an empty
  thinking delta plus a nonempty signature (1604/1692 characters in diagnostic
  samples); raw thinking text length is zero. The parsed ThinkingContent keeps
  that signature. This is opaque signed reasoning, not a missing parser delta.
  The live check now distinguishes signed reasoning from visible thinking and
  does not claim the former exposes a reasoning stream.
- DeepSeek V4.1 Flash: all three checks pass on native Responses. Arithmetic
  returns 423 with 72 nonempty thinking deltas; tool replay and the same PNG
  fixture succeed. This completes native-protocol evidence previously blocked
  by the Go credential.
- GPT-6 Luna: native Responses arithmetic returns 423 with 105 nonempty
  reasoning-summary deltas; tool call and result replay pass. The earlier
  missing-delta finding was observed on the Go/generate path, whose raw stream
  did not contain text deltas for reasoning. It is not a general inability of
  Luna or pi-go to stream reasoning through the native API.
- Luna PNG recognition still fails with the new key. The same synthetic image
  has red/blue/green/yellow quadrants; pi-go sends unchanged image bytes, yet
  native Responses returns yellow/yellow/green/green. Bypassed pi-go entirely
  using bounded standard-library HTTP requests: Responses returned
  yellow/yellow/green/yellow and Chat Completions yellow/yellow/green/cyan for
  the PNG. A separately encoded RGB PNG with no scanline filtering/compression
  also failed (yellow/yellow/green/red), ruling out a Go PNG filter/compression
  detail as the explanation. Each fixture was decoded locally and its quadrant
  center pixels checked before transmission.
- The same image encoded as JPEG (quality 95) returns red/blue/green/yellow in
  two direct HTTP probes and the pi-go Responses probe. DeepSeek recognizes
  the original PNG using the same direct Responses request. Evidence therefore
  localizes the remaining fault to the upstream Command Code/Luna PNG handling
  or recognition path; it does not identify which upstream internal layer is
  responsible. No automatic image conversion or production fallback was added.
  Representative Luna request IDs: PNG Responses gen_01M4WJRVFCYX55HHCV6MVHTBQR;
  PNG Chat gen_01M4WJRZCD70JND9RD5MSCQ34F; unfiltered PNG
  gen_01M4WJVM2M8FWXS6Z9F3FV214G; JPEG through pi-go
  gen_01M4WJZBYR27D19FV4F04KGY45.
- The gated test supports PIGO_COMMANDCODE_LIVE_IMAGE_FORMAT=png|jpeg (default
  png), logs only event types, field sizes and safe protocol parameters, and
  preserves strict image assertions. Final live Haiku/DeepSeek suite and Luna
  JPEG probe pass; Luna PNG remains a documented failure. Focused offline
  Command Code tests, pkg/pigo vet and diff whitespace checks pass. Production
  code, persisted environment settings and the prior pushed commit are
  unchanged; test/work-log changes remain local.

### Model adaptation fixes after GOAT live validation

- User approved automatic PNG-to-JPEG preparation for Command Code GPT-6 Luna.
  The adapter now converts user and tool-result PNGs before protocol selection,
  using Go's standard library, JPEG quality 95, unchanged dimensions and a white
  background for transparency. Caller history stays unchanged; already prepared
  JPEGs are not re-encoded. Other models and formats retain their original data.
  Invalid PNG/base64 and excessive dimensions fail before HTTP. Local decode
  limits are 32 MiB PNG data, 64 Mi pixels and JPEG's 65535-pixel side limit.
- Fixed the shared Anthropic serializer dropping signed thinking with empty
  visible text. Same-model/provider/protocol replay now retains the exact empty
  thinking field and signature; foreign opaque signatures and unsigned empty
  blocks remain excluded. Two-turn Command Code regression coverage reproduces
  the original dropped block and verifies the corrected wire payload.
- Generate requests now trim and clamp requested reasoning levels against model
  metadata, matching native routing: Qwen 3.8 high selects xhigh and minimal
  selects low; off, non-reasoning and non-selectable models omit the effort.
- Regression tests failed before the fixes and pass afterward. Added image
  tests for alpha compositing, unchanged dimensions, caller immutability,
  idempotence, unaffected models, malformed/oversized headers, and actual
  Responses/Completions/upgrade-to-generate payloads. Replaced the older Luna
  fake-PNG fixture with a real PNG. README documents conversion and limits.
- GOAT live validation after production changes: Haiku 5.5 and Qwen 3.8 Omni
  Flash pass reasoning, tool call/result replay and image checks. Luna passes
  tools and the original PNG fixture through automatic JPEG preparation
  (gen_01M4WKXMDTXBTRE5XP9K2EX4WT). No retry or protocol fallback was needed.
- The first Luna reasoning check returned the correct answer plus encrypted
  reasoning, with no visible deltas. The harness previously only recognized
  opaque Anthropic signatures; it now requires a real Responses encrypted
  payload when visible deltas are absent, and checks that payload on replay.
  A follow-up Luna run returned 108 visible reasoning deltas and successfully
  replayed its encrypted block (gen_01M4WM1KTCP109X2FCXXH2V54S followed by
  gen_01M4WM1RKJPNZEEK0WESKGHETQ).
- Haiku's opaque signature replay is verified on real Messages requests,
  including exact signature presence in the outbound payload. One arithmetic
  answer was Markdown-bold 423; the semantic arithmetic check now permits a
  single bold/code wrapper while rejecting extra prose or wrong numbers.
  The final focused run passes both reasoning and continuation, with a
  1700-character opaque signature and no visible thinking text
  (msg_011Cg1iTazVPmvfbKatZjAgD -> msg_011Cg1iTnss5h3mfzyvvJix9).
- Validation: root and examples go test ./... pass; root go vet ./... and
  go build ./... pass; focused Command Code/Anthropic/Kimi/Transform race tests
  pass. Final focused regression tests pass. Live checks use a compiled test
  executable, explicit model selection, MaxRetries=0 and the temporary process
  credential only. No environment file, stored authentication or dependencies
  were changed. No UI testing or release/tag is part of this update.

## 2026-10-14: Publish v0.15.0

- User requested a new pi-go release containing the Command Code catalog and
  live-validation fixes. Latest published version is v0.14.0; choose v0.15.0
  for the new model/protocol support and public sampling configuration surface.
  Include master changes 8d958d9, fe8f5d5 and 48c9a4f, update pigo.Version and
  the examples requirement together, and retain all third-party versions.
- Release notes describe native endpoint selection, bounded upgrade-required
  fallback, opaque reasoning replay, supported effort clamping and Luna PNG
  preparation. Call out lossy JPEG/white compositing and local decoding limits,
  plan-dependent access, logical Responses thinking levels and Go 1.26.2.
- Follow the existing publication process: verify the final release commit's
  six CI jobs, build five CGO-disabled CLI targets from a clean checkout, check
  embedded VCS revision/clean flags and Unix executable modes, and publish a
  new annotated tag plus formal GitHub Release with SHA256SUMS.txt. Download
  and verify every asset and check public Go module resolution. Keep generated
  packaging and publication evidence under ignored dist/release-v0.15.0.
- Reuse the completed implementation tests and paid synthetic model probes
  recorded above. Validate the version bump locally and rely on exact-commit
  CI for the release-wide platform checks. No additional live-model calls,
  downstream repository edits, UI acceptance or new release workflow.
- Exact-release CI 38527695410 exposed an existing Windows OAuth lock race in
  TestOAuthFileStoreCrossProcessCAS: Mkdir returned ERROR_ACCESS_DENIED while
  another process's directory deletion was pending. A normal local stress run
  did not reproduce it, so added a deterministic Windows fixture that marks
  the lock for deletion while keeping its handle open. The regression fails
  before the fix with the same public storage failure.
- Preserve the exclusive directory-lock protocol. Windows creation now uses
  NtCreateFile(FILE_CREATE), distinguishing STATUS_DELETE_PENDING and existing
  name collisions from permission errors before Win32 collapses the status.
  Close the creation handle immediately; keep the existing contention deadline,
  cancellation and stale-lock handling. Other operating systems still use
  Mkdir. Reuse the existing x/sys version; no library or lock-format migration.
  Windows tests cover pending deletion, acquisition after the final handle
  closes, real ACL denial without retry, and extended-length paths. The native
  status and directory lifetime follow Microsoft NtCreateFile/RemoveDirectory
  documentation. Replace only the unpublished local release tag after the fix;
  rebuild all artifacts and require the new exact commit's full CI to pass.
- The Windows deletion-pending regression passes after the fix. All OAuth
  file-store regressions pass for 12 race-enabled iterations using Go 1.26.2
  (the CI toolchain); root all-package tests and vet pass with Go 1.26.4.
  Reference: https://learn.microsoft.com/en-us/windows/win32/api/winternl/nf-winternl-ntcreatefile

## 2026-10-15 - Preserve provider failure origin for relay diagnostics

- Repair the error-origin loss at the SDK boundary. ProviderFailureOf reads a
  structured provider_failure diagnostic from AssistantMessage; the diagnostic
  survives cloning, streamed terminal errors and Context JSON persistence.
  Native Chat Completions, Responses and Anthropic Messages identify explicit
  upstream HTTP/error events, interrupted response reads/missing terminal
  events, and response decoding failures. Local callbacks, cancellation and
  unclassified SDK failures remain distinct from upstream failures.
- Preserve original SDK error text and add interrupted HTTP error-body evidence.
  Error wrappers keep errors.Is/As identity. Retry predicates, counters, delays,
  output/usage guards and configured budgets are unchanged; diagnostics are
  evidence only and never grant retry permission.
- P1 regression extends protocol failure coverage because prior stream/result
  tests did not assert error origin and persistence together. Cover the reported
  HTTP-200 ambiguity, malformed JSON/field types/finish reasons, EOF, DONE without
  a terminal event, reader failures, non-2xx and interrupted error bodies across
  the three native protocols. Existing retry and HTTP evidence tests also pass.
- Verified: focused pkg/pigo ProviderFailure, ProviderHTTP, HTTPStreamClient,
  OpenAI Responses/Completions, Anthropic, stream retry and callback contracts
  (2.759s), plus go vet ./pkg/pigo. No whole-repository tests/race or paid live
  model requests. No dependency or source-version changes.
- User authorizes pushing this repair to an independent source branch so
  ai-relay can pin a downloadable immutable commit. Formal release/tag and
  production deployment are outside this step.
- Final source audit found that the Anthropic hosted continuation boundary
  returned an untyped missing-terminal error after recording its typed version,
  so the outer error handler overwrote the diagnostic. Extend the existing
  hosted missing-message-stop regression: it fails with sdk_error/unclassified
  before the repair and passes after propagating the same typed error. Focused
  diagnostic/hosted/Anthropic/retry tests (0.359s) and pkg/pigo vet pass.
- Pre-push consumer review reproduced a false response_parse_error for local
  request serialization: an invalid RawMessage returned by OnPayload raises a
  JSON syntax error before any HTTP request. Remove JSON-type guessing from
  the generic error recorder; response readers retain explicit classification
  at the decoding boundary. Extend the existing P1 diagnostics test to assert
  sdk_error/unclassified, retained error text and zero dispatches. The new case
  fails before the fix; focused protocol/HTTP/hosted/retry/callback tests
  (2.627s) and pkg/pigo vet pass afterwards. Retry behavior remains unchanged.

## 2026-10-23 — Explicit trusted skill catalogs

- Add opt-in `agent/skills`, inspired by Pi coding-agent's metadata catalog and
  on-demand SKILL.md loading. Keep skill discovery/read lifecycle out of the
  single-agent loop and document that skills are guidance, not permissions.
- Require explicit trusted roots, strict typed frontmatter, deterministic
  first-valid-wins diagnostics, bounded text/discovery and confined resource
  reads through pinned Go `os.Root` handles. Reload atomically publishes the next
  index; fatal errors preserve the previous snapshot. No HOME scan, network,
  execution, dependency installation, tenant policy or document business layer.
- Add only yaml.v3 v3.0.1; reuse existing cloud cache for offline validation.
- Focused package race tests and vet pass with Go 1.26.5 on Linux. Coverage includes
  malformed metadata, catalog escaping, path and symlink confinement, duplicate
  selection, limits, metadata changes, retained handles and concurrent reload.
  No live models, CI, release/tag, or deployment performed. Windows/macOS runtime
  behavior and downstream JZ integration remain unverified.
- Existing `agent` tests also pass; Windows amd64 skill tests cross-compile.
  Broader `agent/toolset` verification could not start with the offline cache
  (missing wazero v1.12.0, x/oauth2 v0.35.0, x/sync v0.20.0); no claim of a
  complete repository regression pass is made.

### Compile-time FS skill snapshots

- Add `NewFS` / immutable `FSCatalog` for trusted `embed.FS` skill bundles, sharing
  the strict frontmatter parser and prompt formatter with the disk catalog.
  Construction copies bounded text; subsequent reads never access the source.
  Relative FS roots, text/entry/depth/aggregate limits, first-name diagnostics,
  symlink/special-resource rejection and detached metadata are covered by tests.
- Expose an application-assigned version label, not a digest or permission claim.
  No runtime reload, remote install, execution, tenant logic, or real deployment.
- MapFS and actual go:embed fixtures cover immutable reads after source changes,
  disk/FS semantic parity, explicit-only skills, path rejection, all size limits,
  invalid text, symlinks, bundle boundaries and concurrent reads. Linux race tests
  and vet pass with the existing offline Go 1.26.5 toolchain.

## 2026-10-23 - Integrate provider diagnostics for downstream upgrades

- The latest master declares version 0.16.0, but its published module omitted
  the three provider-diagnostic fixes already consumed by ai-relay. A temporary
  consumer modfile reproduced undefined ProviderFailureOf and failure-kind
  constants. The user explicitly authorizes integrating and pushing these
  existing fixes before updating ai-relay to a downloadable module revision.
- Merge the provider-failure-diagnostics branch into current master. Resolve
  the worklog-only conflict by retaining both dated entries. Provider production
  code matches the previously consumed diagnostics branch; the new skill
  catalog APIs and version declaration remain intact.
- Integration tests exposed fixture assumptions. Stream/complete comparisons
  now ignore per-call diagnostic timestamps on a copied slice while retaining
  every diagnostic field. Embedded skill resources compare with the actual
  embedded bytes, including Windows CRLF. Reload failure uses a missing empty
  root on all platforms; Unix still checks reads across rename, and Windows
  checks rename after Close to prove successful and failed reloads release
  their handles. The two skills failures reproduce on unmodified master.
- Windows Go 1.26.5, GOWORK=off: focused diagnostics, hosted continuation and
  fixture regressions pass; full pkg/pigo and agent/skills race tests pass;
  package vet, module verification and tidy-diff pass. Tidy adds missing sums
  for yaml.v3's existing test dependency without changing module versions.
- Publication is an ordinary master fast-forward containing both histories.
  No existing tag is moved and no release, binary packaging, paid provider
  call, deployment or UI acceptance is performed. Full repository/agent/runtime
  suites and non-Windows execution are outside this integration check.

## 2026-10-23 - Port independent JZBeacon agent improvements

- Add host-owned ToolDefinition.MaxArgumentBytes. Check raw JSON before parsing,
  parsed and schema-normalized JSON, and before-hook mutations before approval
  or execution. Direct/model/child calls share the existing lifecycle. Child
  resource bounds remain independent; failure code/reason is resource/argument_bytes
  with not-started/not-dispatched facts and parser/hook error causes preserved.
- Add agent/strictschema as an opt-in closed-shape declaration converter and
  optional-null omission normalizer. Freeze schemas, preserve scalar constraints,
  empty values and numeric lexemes, enforce input/output bounds, and reject
  ambiguous or unsupported shapes. It does not enable provider strict mode or
  replace the ordinary schema/business validator. No dependency is added.
- Extend session.CompactionOptions with ProtectedTailMessages. The existing
  complete-turn planner retains the protected suffix and tool pairs, alongside
  token retention and current system declarations, without rewriting a plan after
  selection or mutating the durable branch.
- Keep JZ-specific context epochs/CAS, tenant/source authorization, task plans,
  memory-space ownership, result receipt deduplication, endpoint network policy,
  relay-specific token estimation and published route output budgets in the host.
  Complete-turn compaction and MCP catalog validation already exist in pi-go.
- Windows Go 1.26.4, GOWORK=off: all agent/... tests passed; agent, agent/session
  and agent/strictschema race tests passed; agent/... vet and diff checks passed.
  Tests use local fakes only. Provider/live/full-repository suites were not run.
- Work is isolated from the original pi-go checkout's existing edits. JZBeacon's
  dependency pin and application code are unchanged; no local replace, release
  tag, production operation or new SHA-based scheme is introduced.

## 2026-10-23 - Fix PR 33 omission and preparation-error regressions

- Reproduce both review findings with new failing regressions before changing
  production code. The default anyOf validator deliberately coerces values in
  branch order, so retain that existing runtime contract and fix the generated
  nullable declaration: match exact null first, guarded by enum=[null]. This
  keeps omitted scalars null and prevents empty strings, zero or false from
  entering the null branch after failing their original constraints.
- Cover raw and parsed default tool arguments, nested objects/arrays, empty
  containers, required nulls and valid scalar zeros. Verify minLength, pattern,
  numeric minimum, enum and const failures stop before approval or execution;
  valid values and optional null omission still work.
- Preserve parser and before-hook errors inside Unicode rejections by joining
  their causes under the existing typed error. Keep the invalid_unicode reason,
  not-started/not-dispatched facts and safe presentation. Direct and child-call
  regressions verify both errors.Is chains and that host error text stays out
  of the displayed error.
- Windows Go 1.26.4, GOWORK=off: focused regressions pass after the fix;
  go test -mod=readonly ./agent/... -count=1, race tests for agent, agent/session
  and agent/strictschema, go vet -mod=readonly ./agent/... and git diff --check
  pass. Provider/live, full-repository and non-Windows tests were not run.
- Update the existing draft PR branch using a normal push and retain its
  [skip ci] publication convention. No dependency, version or tag changes.

## 2026-10-23 - Resolve the five skills review findings

- Reproduce the UTF-8 BOM failure in both disk and FS catalogs before changing
  production code. Strip exactly one leading BOM before checking frontmatter;
  preserve BOM characters in the body and preserve all resource bytes. Expand
  disk/FS parity tests across LF, CRLF, BOM+LF and BOM+CRLF, including raw
  SKILL.md reads. Cover BOM with an empty body, misplaced/repeated BOMs and YAML
  merge-key rejection without weakening the existing strict metadata checks.
- Replace archived gopkg.in/yaml.v3 with go.yaml.in/yaml/v3 v3.0.5 from the
  [YAML organization](https://github.com/yaml/go-yaml). Maintenance checked on
  2026-10-23: the selected stable version was released on 2026-07-26, the v3
  branch was updated on 2026-10-13, and the repository is active. Its Go 1.16
  minimum and pure-Go implementation fit this module; the Node API is unchanged.
  v3 is the maintained stable/security-fix line; v4 remains a release candidate.
  The alternative goccy/go-yaml had no repository update within six months,
  so it was not selected. Open-issue searches found no Windows/Go 1.26 matches;
  local compatibility is established by the Windows checks below, not that search.
- Retain and verify the already-integrated Windows reload/close regression and
  embedded-resource byte comparison. Failed reload keeps the previous snapshot,
  Close releases Windows handles, and embedded CRLF resources remain unchanged.
- Tidy removes the old YAML and check.v1 entries from the root module. Root and
  examples resolve their complete dependency graphs with -mod=readonly. The
  examples module retains its existing indirect YAML dependencies and versions.
  Add these graph checks to CI and include agent/skills in the existing five-OS
  race matrix. Only standard Go dependency checksum entries change; no custom
  content hashes or version/tag changes are introduced.
- Windows Go 1.26.4, GOWORK=off, live-model tests disabled: agent/skills race
  tests pass; root and examples both pass full go test -mod=readonly -count=1
  ./..., go vet -mod=readonly ./..., go list -mod=readonly -m all, go mod verify
  and go mod tidy -diff. The examples tidy comparison required local LF
  normalization of checkout-only CRLF, with no dependency/content diff.
  git diff --check passes. Linux/macOS execution and the CI matrix were not run.

## 2026-10-23 - Review latest PR 33 after repository synchronization

- Fetch origin and confirm local master already matches origin/master. Preserve
  all eight pre-existing modified paths. Review the latest open draft PR 33 in
  its existing clean checkout; do not modify its production code or PR state.
- Reproduce a strictschema integration defect: the default agent validator
  coerces optional null scalars into empty strings, zero or false before
  Normalize can remove them. With an optional minLength=1 string, an explicit
  empty string is instead coerced to null and omitted, allowing execution that
  the original schema rejects. The regression test uses a custom raw parser
  and therefore misses the ordinary parser path.
- Reproduce lost error identity when a before hook both mutates an argument to
  invalid Unicode and returns a sentinel error. MaxArgumentBytes=0 preserves
  errors.Is; enabling the new limit drops the hook cause in the Unicode check.
  The corresponding post-parser Unicode branch also replaces the original error.
- Windows Go 1.26.4, GOWORK=off: agent/... tests and vet pass, as do race tests
  for agent, agent/session and agent/strictschema and the PR diff whitespace
  check. Standalone local executables reproduce both findings without changing
  the reviewed checkout. The PR has no remote CI results; live providers,
  non-Windows execution and full-repository tests were not run in this review.

## 2026-10-23 - Re-review and merge PR 33

- Re-review the complete latest PR diff, the exact-null omission declaration,
  parser/hook error chains, argument limits and protected compaction boundary.
  No remaining blocking findings. Confirm the reviewed head is unchanged from
  the previously passing three-package race run and includes current master.
- On Windows Go 1.26.4 with GOWORK=off, focused strictschema/argument-budget/
  protected-compaction regressions pass. Both root and examples modules also
  pass go test -mod=readonly ./... -count=1 and go vet -mod=readonly ./... with
  live-provider tests explicitly disabled. PR diff whitespace checks pass.
- Update the PR validation evidence, mark the draft ready and merge through
  GitHub with an expected-head guard under the user's authorization. Confirm
  GitHub reports merged, remote master contains the reviewed head and the merge
  tree exactly equals the tested tree. No source changes were needed this pass.
- Pre-merge remote CI had no results. Non-Windows execution, live providers,
  post-merge remote CI and a full-repository race suite are not verified here.
  Preserve the primary checkout's existing eight modified paths; its local
  master remains at its prior commit rather than rewriting uncommitted work.

## 2026-10-23 - Synchronize local master while preserving local edits

- Fetch origin and fast-forward local master to the merged PR 33. Only the
  shared worklog overlaps the eight existing modified files, so temporarily
  stash that path and keep the other seven files in place.
- Resolve the worklog append conflict by retaining all incoming and local
  entries. Restore the original unstaged state and verify the other seven
  files byte-for-byte against the pre-sync snapshot.
- Confirm local master matches origin/master, the index has no staged or
  unresolved changes and git diff --check passes. Keep the existing stashes;
  remove only this synchronization's temporary stash after verification.
  This operation does not commit or push the preserved local work.

## 2026-10-23 - Prepare minor version 0.17.0

- Advance pkg/pigo.Version from 0.16.0 to 0.17.0 for the additive agent and
  provider APIs merged since the previous version declaration. Add release
  preparation notes covering argument bounds, strict-schema omission, protected
  compaction tails and classified provider failures.
- Retain the examples module's existing published-version requirement and its
  local replacement, following the previous version-preparation convention.
  Preserve all pre-existing uncommitted files and earlier worklog entries.
- Windows Go 1.26.4, GOWORK=off: go test -mod=readonly ./internal/cli -count=1
  passes; compile cmd/pigo and verify pigo --help reports pigo 0.17.0. Full
  repository and live-provider suites are not rerun for this metadata update.
- This request updates local version metadata and notes only; no commit, push,
  Git tag, GitHub Release or binary publication is performed.

## 2026-10-23 - Prepare v0.17.0 source tag publication

- The user authorized committing and pushing the version update and creating
  the annotated v0.17.0 tag. Scope the commit to the version constant, release
  notes, examples module version and these version worklog entries. Preserve
  the earlier local skills, dependency, CI and worklog edits outside this commit.
- Advance the examples requirement to github.com/Icatme/pi-go v0.17.0 while
  retaining the existing local replacement. Refresh the release notes for
  source-tag publication; no GitHub Release or binary assets are included.
- Validate an isolated snapshot of the committed baseline plus the two version
  declarations, excluding unrelated local changes. Windows Go 1.26.4,
  GOWORK=off, live-provider tests disabled: root and examples both pass
  go test -mod=readonly ./... -count=1 and go vet -mod=readonly ./...;
  examples resolves the expected local v0.17.0 module. The compiled CLI
  reports pigo 0.17.0. Non-Windows execution and remote CI are not verified.
- Publication uses one atomic push for master and the annotated tag, followed
  by remote-ref verification. Normal Git commit/tag identities are checked
  for this publication; no additional checksum scheme is introduced.

## 2026-10-23 - Review and publish the remaining skills changes

- Review all eight remaining modified paths before the authorized commit/push.
  No blocking findings. The parser removes exactly one initial UTF-8 BOM before
  checking the frontmatter delimiter; body BOMs and raw resource text remain
  intact. Disk/FS parity covers LF, CRLF, optional leading BOM and raw reads;
  malformed metadata, duplicate BOMs, aliases and merge keys remain rejected.
- Recheck the YAML dependency against upstream sources: the original repository
  is archived; the YAML organization fork is active, with recent main-branch
  work on 2026-10-22 and v3.0.5 released on 2026-07-26. Its Go 1.16 minimum
  fits this module. v3 receives security fixes only; the current v4 version is
  still v4.0.0-rc.6, so keep the stable v3 API for this focused change. The
  alternative goccy/go-yaml's latest commit is dated 2026-04-07, over six months
  ago. Upstream v3 CI is Linux-based; Windows compatibility is checked locally.
  Sources: https://github.com/yaml/go-yaml/blob/main/README.md and
  https://github.com/yaml/go-yaml/releases/tag/v3.0.5.
- Windows Go 1.26.4, GOWORK=off, live-provider tests disabled: skills race tests
  pass. Root and examples both pass go test -mod=readonly ./... -count=1,
  go vet -mod=readonly ./..., go list -mod=readonly -m all, go mod verify and
  go mod tidy -diff. Changed Go files are gofmt-clean and diff checks pass.
  No production code or regression-test repairs were needed during this review.
- Include the earlier preserved worklog entries in the authorized eight-file
  commit. Publish to master without moving the existing v0.17.0 source tag.
  Non-Windows execution and post-push remote CI are not verified here.

## 2026-10-23 - Reorganize the README and documentation navigation

- Reduce the root README from 437 to 160 lines, with installation, a complete
  quick start, CLI usage, package responsibilities and runnable example links.
  Replace the overlapping highlights/positioning sections with a short overview.
- Move provider/authentication details, account quotas, model streaming/sampling
  and development commands into four focused guides under docs/. Rebuild the
  documentation index around guides, agent references, MCP and design notes.
  Preserve the existing provider, quota and sampling contracts in their guides.
- The quick start now reads an environment credential, bounds the request with
  a context deadline, checks its stop reason and prints the text response.
  The streaming guide handles events, final results and cancellation explicitly.
- Documentation validation: 77 local links/anchors resolve; Markdown fences and
  whitespace checks pass; all 14 PowerShell blocks parse. Four Go snippets
  (quick start, streaming, sampling and quota) compile with GOWORK=off and
  -mod=readonly. These snippets are not executed against live providers.
  git diff --check passes. Full test suites are not rerun for this docs-only change.

## 2026-10-23 - MIT licensing and v0.17.1 release preparation

- Add the standard MIT license for Icatme and pi-go contributors, preserving
  Mario Zechner's original Pi AI copyright notice. Add the README license
  badge and section; retain the existing QuickJS upstream notices.
- Include the preceding README/documentation reorganization in this release.
  Advance pkg/pigo.Version and the examples module requirement to 0.17.1;
  keep the published v0.17.0 tag intact. Add release notes for the 0.17 series.
- Windows Go 1.26.4, GOWORK=off, all live gates disabled: root and examples
  pass go test -mod=readonly -race ./... -count=1, go vet -mod=readonly ./...
  and go mod verify. The MIT grant matches the upstream text. Local Markdown
  links/anchors, code fences, whitespace and git diff --check pass. The four Go
  documentation snippets were compiled during the preceding README update.
- Prepare five CGO-disabled CLI archives from the clean release commit:
  Windows amd64, Linux amd64/arm64 and macOS amd64/arm64. Package the root MIT
  license, Go runtime license and the linked modules' license/notice files.
  Gate publication on build metadata, archive contents, Unix executable modes
  and the packaged Windows CLI version banner. SHA256SUMS.txt is included only
  for download integrity; no additional source checksum scheme is introduced.
- The authorized release uses a new annotated v0.17.1 tag and GitHub Release.
  Download verification and the resulting publication status are reported on
  the release page and in the task reply. Linux/macOS runtime acceptance and
  live provider calls are separate from local cross-compilation evidence.

## 2026-10-28 — CommandCode v0.7.10 selective catalog sync

- Compared upstream `patlux/pi-commandcode-provider` at
  `63c8e5ccea73850266c34e655d3a76039316d4aa` (v0.7.10 / CLI 1.88.0)
  against pi-go master `d831f6c39848d326962d82b2f8cf0f5b3805c295`.
  Updated the CLI snapshot header and seven newly documented model capability
  entries; added eight upstream reviewed display prices. Existing prices and
  tiers remain unchanged. This is an estimate snapshot, not current billing.
- Removed the two retired free Ling entries and MiMo 2.5/2.5 Pro from built-in
  models, capabilities and estimated prices. No alias from a retired/free model
  to a paid model is introduced. Existing user configurations and cached catalogs
  are not deleted; a stale cache can still contain retired IDs until refresh.
  Newly documented models remain discovery-only:
  no guessed native endpoint, context limit or automatic model switch is added.
  Kimi K3.1 Pro remains text-only/non-reasoning with unknown capabilities until
  upstream publishes metadata. DeepSeek `off` keeps pi-go's existing normalized
  mapping rather than forwarding an `off` reasoning parameter.
- This is not a 502 fix claim. JZ uses relay-owned native adapter contracts;
  no generate fallback, retry count, auth, quota query or relay contract changes
  are included. Upstream v0.7.8's JS iterator fallback and quota cancellation
  mechanisms are not copied blindly into Go. pi-go's public QueryQuota already
  supplies one default 15-second context deadline; custom transports ignoring
  context are not newly claimed as covered.
- Regression coverage checks discovered model capabilities/prices/header,
  endpoint preservation, conservative unknown capabilities, no implicit model
  enablement and retired metadata removal. Live provider/model calls, CI,
  release and deployment are not part of this batch.
- Cloud offline validation (Go 1.26.10, live flags disabled): CommandCode focused
  tests and root `go test -mod=readonly -count=1 ./...` passed. After adding the
  JSON discovery regression, full provider `-race` passed (28.800s) and root
  `go vet -mod=readonly ./...` passed. Independent source review accepted the
  final changes. Windows and real providers were not run. Publication is a
  non-CI-matching branch only: a PR targeting master would trigger the existing
  workflow, so no PR, merge, release or downstream dependency bump is performed.

## 2026-10-28 — v0.17.2 combined release candidate

- Combined reviewed catalog commit `271976a438687c22dfe3f672ad1ec674b9fa5446`
  and Responses diagnostic commit `77484dac232f820cc8e973d94adfdc7c00a931a8`.
  Prepared package/examples version 0.17.2 and candidacy/compatibility notes.
- Go 1.26.10 cloud offline validation: root tests and vet, provider race tests
  (29.253s), module verification, examples tests and vet passed. Independent
  combined source review found no blocking issue. Live calls and Windows/macOS
  execution were not performed. The candidate is not evidence of a resolved
  real-world 502 or deployed downstream applications.
- Publication remains blocked by the no-CI requirement: master PR/push triggers
  the existing workflow. No workflow was disabled and no feature-branch tag was
  substituted for mainline integration. The current connector also lacks tag/
  release upload operations, and the cloud GitHub CLI is not authenticated.
  This candidate branch is not a published version and must not be used as a
  claim that v0.17.2 already resolves through the module proxy.

## 2026-10-28 — Owner-requested manual-only GitHub CI

- Removed automatic push and pull_request triggers from the sole Go tests
  workflow after the owner explicitly requested disabling automatic GitHub CI.
  Retained workflow_dispatch and all existing jobs/permissions unchanged; no
  manual run is dispatched. This applies only to pi-go, not account-wide settings.
- Parsed both YAML versions and verified that only the event triggers change.
  The configuration-only commit precedes release-candidate integration; GitHub
  evaluates push workflows from the pushed tip, whose triggers exclude push.
  No skip marker or temporary workflow-disable/re-enable race is used.

## 2026-10-28 — Final candidate and manual-only CI integration

- Combined the reviewed v0.17.2 candidate with CI-only master commit
  `028cb4e2305b78719487853447e34947f6c82d1e`, preserving both parent histories.
  Compared the final source tree: runtime and tests are unchanged from the
  candidate validated above; only CI configuration and status documentation
  differ. The sole workflow remains manual-only; no run is dispatched.
- This resolves the CI configuration blocker, not the release credential gap.
  A tag, release assets and downstream module resolution remain separate gates.

## 2026-10-28 - Publish the v0.17.2 source tag

- Fast-forward the clean local master to the reviewed remote integration.
  Keep the prepared package and examples versions at 0.17.2; update the release
  notes from candidate status to source-tag distribution.
- Windows Go 1.26.4, GOWORK=off, all live-provider gates disabled: focused
  CommandCode catalog and Responses error-evidence regression tests pass.
  Root and examples both pass go test -mod=readonly ./... -count=1,
  go vet -mod=readonly ./... and go mod verify. Full provider race tests pass;
  a compiled CLI reports pigo 0.17.2. git diff --check passes.
- Publication uses an atomic push of master and a new annotated v0.17.2 tag,
  followed by remote-ref and direct Go-module resolution checks. Existing
  public tags remain intact. No additional source or artifact hashes are added.
- This request publishes the source tag without a GitHub Release or binary
  downloads. GitHub CI remains manual-only and no workflow is dispatched.
  Non-Windows execution, live providers and downstream deployment are outside
  these local validation results.

## 2026-11-01 — Exact JSON evidence for completed tool calls

- Added optional original argument JSON on completed tool calls from Responses,
  OpenAI chat completions, DeepSeek chat, Anthropic Messages and Command Code.
  The in-memory evidence survives event/result cloning. Existing argument maps
  and serialized conversation formats keep their existing representation.
- Added local transport regressions for large integers and duplicate keys in
  terminal arguments, including a Responses call with no argument delta.

## 2026-11-02 — Kiro watchlist and tested development integration

- Carry #50's explicit upstream/plugin watchlist into the Kiro development stack,
  preserving its source commit as an additional remote merge parent. Existing
  instructions and other plugin baselines are unchanged; Kiro implementation
  wording now points to docs/kiro-followup-status.md instead of saying absent.
- Read-only upstream main remains dd93f2e (package version 0.12.3), dated
  2026-10-29 22:21:36 UTC. No new main delta observed; tag-list API unavailable.
- Latest code at #111 includes independent synthetic Go/race tests of scoped
  credentials, explicit buffered/live-text registration and internal mixed
  text/tool worker. Final code full-repository race and vet passed with Go1.26.2;
  this documentation integration leaves code blobs unchanged.
- Draft branches only: no master merge, release/deployment, automatic login,
  real credential/service/tool calls or CI dispatch. Community protocol evidence
  and fake tests do not prove service authorization, account/model availability,
  actual billing or complete upstream compatibility. See status document for
  exact tests, source links and remaining public mixed-Agent integration.

## 2026-11-02 — Explicit incremental text/tools registration

- Upstream baseline remains pi-provider-kiro dd93f2e / package0.12.3 (main checked
  at 05:09 UTC; no new main delta). Added a distinct public incremental config,
  options and API registration; existing buffered/live-text modes retain behavior.
- Uses live provisional text plus completed-only tool lifecycle. Actual no-tools
  and tool-enabled fake Agent tests now cover Auto/session opt-in, permission deny,
  cancellation upon ToolCallEnd, truncation/late Close, exact9007199254740993 raw
  argument replay and execution. All tools/services in tests are local fakes.
- Official Go1.26.2, cached deps, live flags disabled: focused registration/Agent
  race repeated three times passed1.172s; final code full-repository race passed
  (pigo30.590s), go vet, gofmt and diff checks passed. Parent review was independent
  static inspection, not a second execution. See incremental registration doc.
- This remains a draft development branch, not master/release/deployment. No
  real credentials, service calls, CI dispatch or automatic login/model setup.
  Preview text cannot be revoked; a tool lifecycle event is never authorization
  without complete successful result and current schema/permission/context checks.

## 2026-11-02 — Offline refresh response semantics

- Compared pinned pi-provider-kiro dd93f2e src/oauth.ts and test/oauth.test.ts.
  Independently implemented supplied-response parsing for IDC, desktop and
  external-IDP families, keeping exact scope and actual expiry separate from
  refresh-after. Unknown/new fields and missing expiry deliberately reject.
- No credentials discovered, sources replaced, endpoints called, timers started,
  persistent access created, CLI/IDE data read/written or real refresh performed.
  Only omitted desktop/IdP refresh fields retain caller's old token; null/empty
  reject. IDC needs rotation evidence. Secrets are excluded from JSON/fmt output.
- Official Go1.26.2 offline/cache-only: focused refresh race x3 passed1.052s;
  full repository race passed (pigo30.731s), go vet/gofmt/diff checks passed.
  Parent review was static, not independently executed. Synthetic tests cover
  expiry bounds/overflow, scope/family conflict, unknown fields and redaction.
- Still a draft-only internal parser, not automatic OAuth/login or proof of
  endpoint/account/billing compatibility. No CI or real service calls.

## 2026-11-02 — Scoped offline catalog selection

- Kept pinned management/models baseline dd93f2e. Bound parsed catalog evidence
  to caller-asserted profile/region and observation time; selection requires
  explicit current time/maxAge and alias versus exact-service-ID namespace.
- No fetch/cache/default model/registry/entitlement claim. A concrete alias can
  equal another record's service ID despite unique aliases, so lookup never
  guesses namespace. Returned limits/schema/metadata are detached; no properties
  or prices inferred from missing fields. Catalog JSON/fmt hides private state.
- Official Go1.26.2 offline/cache-only: final focused race x3 passed1.080s;
  full-repository race passed (pigo30.947s), vet/gofmt/diff checks passed. Four
  original tests cover scope/freshness boundaries, explicit namespace ambiguity,
  nil limits, 16 concurrent mutable return copies and invalid observations.
  Parent review was static only. No live credentials/service/CI or deployment.

## 2026-11-02 — Offline scoped management request assembly

- Compared dd93f2e management.ts requestManagement/ListAvailableModels wire shape.
  Added a construct-only GET for explicit region/profile/origin/UA, safe query
  escaping and one explicit scoped credential callback. No default network,
  profile/region discovery, token inference, retries or registry changes.
- Existing User-Agent validation is extracted unchanged for both request paths.
  Management requests intentionally omit POST target/content and runtime headers.
  Returned headers/URL remain sensitive and must not be logged or redirected.
- Go1.26.2 cached dependencies/live flags disabled: focused catalog/client-header
  race x3 passed1.041s; full repository race passed (pigo31.546s), vet/gofmt/diff
  checks passed. Three original tests exercise all auth families, malformed
  inputs, scope/cancellation/error and callback option-mutation isolation.
  Parent review was static only. No real credential/service/CI/merge/deployment.

## 2026-11-02 — Injected catalog response pipeline

- Joined explicit scoped management request to one injected executor and bounded
  JSON response handling, then Close-validated explicit clock and scoped catalog.
  No default network, profile probes, retry/cache/automatic model registration.
- HTTP200/MIME/UTF8/encoding/length guards, maxBytes+1 EOF probe, sticky reader
  errors and no-progress limit apply. Response+transport error still closes body;
  Close failure/cancellation discard catalog. No raw errors or tokens logged.
- Go1.26.2 offline/cache-only: final focused race x3 passed1.042s; final full
  repository race passed (pigo31.108s), vet/gofmt/diff checks passed. Four original
  tests cover blocked Close ordering, status/header/length/read failures, exact
  budget, final bytes+error/wrappedEOF, nil response/body and clock rejection.
  Parent review was static, not a second execution. All I/O is injected fake.
- Scope/timestamp are assertions and executor must cooperate with cancellation;
  no real service/account/billing validation, CI, merge or deployment.

## 2026-11-02 — Explicit public catalog observations (draft, stacked on #117)

- Baseline: pi-provider-kiro v0.12.3 dd93f2e; independently authored public-facing
  cases extend management/models scenario coverage, without copying upstream code.
- Added explicit FetchKiroModelCatalog config with required injected scope/auth/
  executor/clock/limits; opaque immutable catalog and observation values; Models
  and explicit alias/service Select require exact scope and freshness. Detached
  raw getters preserve metadata/numeric evidence, absent limits stay absent.
- Shared prior scoped guard/clone semantics; no automatic registration/cache/
  login/refresh/default model/network. Scope/time are caller assertions, not
  entitlement. Runtime service-ID routing and real service acceptance remain open.
- Three external-package Go tests cover no registration, callback lifecycle and
  redaction, Close-before-clock, nil/zero values, deep-copy/concurrent getters,
  scope/age rejection, exact large integers, missing limits and opaque formatting.
- Actual validation: official Go 1.26.2 cloud, cached dependencies, live flags off;
  final focused public/scoped race x3 passed (1.047s); final full repository
  go test -race ./... passed (pigo 31.687s; other packages passed/cached);
  go vet ./..., gofmt and git diff --check passed. Parent independent static
  review found no definite blocker; it did not independently execute tests.
- No CI dispatch, real account/network/tool execution, master merge or deployment.
  See kiro-public-catalog-observation.md for public API ownership/trust boundaries.

## 2026-11-02 — Explicit catalog service-ID to runtime regression (draft)

- Stacked on #118; no production implementation change. Independently authored
  scenario from the upstream dd93f2e distinction between host alias and kiroModelId.
- Synthetic catalog intentionally has overlapping alias/service namespaces.
  Public Select(ServiceID) feeds caller-owned Model.ID; public registration and
  StreamSimple preserve exact ID in current/history wire paths and final result.
  Catalog/runtime are each invoked once; registration invokes neither callback.
- Documentation now explains manual ServiceID mapping and explicitly excludes
  automatic alias resolution, per-dispatch catalog freshness, capability defaults,
  entitlement, model registration and real endpoint compatibility guarantees.
- Actual official cloud Go 1.26.2/cached dependencies/live flags disabled:
  final catalog-runtime/public focused race x3 passed 1.042s; full repository
  go test -race ./... passed (pigo30.407s, others passed/cached); go vet ./...,
  gofmt and diff check passed. Parent independent static review found no definite
  blocker; no independent execution by reviewer. No real service or CI dispatch.

## 2026-11-02 — IDC-only offline refresh request (draft)

- Baseline community oauth.ts dd93f2e442–467 plus official AWS CreateToken docs
  read on 2026-11-02. Independently implemented standard-partition regional OIDC
  JSON POST with explicit clientId/clientSecret/refreshToken/refresh_token grant.
- Required explicit UA, context and encoded-byte budget; no arbitrary endpoint,
  China/GovCloud/isolated suffix guessing, default client, executor, credential
  source, token import, refresh execution or persistence. Region syntax does not
  prove endpoint availability/account authorization. This is an internal helper.
- Input options JSON/fmt hide secrets; fixed errors; request body intentionally
  contains secrets and must not be logged/persisted/redirected. GetBody absent
  removes only convenience replay, not a transport-enforced retry guarantee.
- Three original tests cover exact fields/URL/headers, escaping and exact byte
  budget, secret-free diagnostics, invalid inputs/partitions and cancellation.
- Official cloud Go1.26.2, cached dependencies/live flags off: focused IDC race x3
  passed1.032s; full repository race passed(pigo31.276s, other packages passed/
  cached); vet/gofmt/diff passed. Independent parent static review found no definite
  blocker, not independently run. No CI/master merge/deploy/live service calls.
- Follow-up: request and prior response parser remain disconnected; any sender,
  source mutation, client registration or actual login requires separate review.

## 2026-11-02 — Injected IDC attempt, fake-only (draft)

- Stacked on #120. Joins strict request and response components with exactly one
  explicitly injected executor call; no default client, redirect/retry, login,
  client registration, source mutation, credential persistence or live call.
- Validates scope-region and policy before executor; reuses existing bounded JSON
  transport reader for status/MIME/encoding/length/EOF/Close. Clock/parser run only
  after successful Close; all failures return zero secret result and fixed error.
- Four original test functions cover input snapshot mutation, exact request,
  close-gated rotation/expiry, blocked Close withholding result, response+error,
  302/401/header/length/budget/read/close/cancel/JSON/missing-rotation/clock failures
  and preflight preventing executor. Rejected response bodies are not read.
- Sources retained: official AWS CreateToken and community dd93f2e. Required IDC
  rotation remains a documented conservative difference from optional official
  refreshToken. Callback behavior is trusted, cooperative; plaintext memory is
  not zeroized and bodies must never be logged/redirected. No account proof.
- Actual official cloud Go1.26.2/cached deps/live disabled: final focused race x3
  passed1.035s; full repository race passed(pigo30.669s, others passed/cached);
  vet/gofmt/diff passed. Parent independent static review found no definite
  blocker, not independently executed. No CI/master merge/deployment.

## 2026-11-02 — Explicit caller-owned public IDC refresh (draft)

- Stacked on #121. Public RefreshKiroIDC requires explicit scope/client inputs,
  request/response budgets, lifetime/skew, clock and executor. Opaque result getters
  return copied in-memory credentials/rotation/expiry only. No defaults, source
  updates, persistence, login, registration, retries or live service calls.
- Public typed error exposes ExecutorInvoked only: false means this helper did
  not invoke it; true means server-side rotation outcome may be unknown even if
  no/partial/all body was read or response/Close/parse/clock failed. Not a sent flag
  or retry-safe classification. No raw error retained, no old-token validity claim.
- Three original external-package tests cover success/getters/ownership, opaque
  fmt/JSON (callback config deliberately not JSON-serializable), errors.As/nil/zero values,
  preflight no dispatch, and each indeterminate rotation stage with single call.
- Final official cloud Go1.26.2/cached dependencies/live flags off: focused public
  IDC race x3 passed1.038s; final full repository race passed(pigo31.042s, others
  passed/cached); vet/gofmt/diff passed. Independent parent static review found
  no definite blocker; it did not independently run tests. No CI/master/deploy.
- Required response rotation remains a conservative IDC subset. Executor must
  not redirect/retry/log and must honor cancellation; plaintext is not zeroized.
  Real endpoint/account/client compatibility remains unverified.

## 2026-11-02 — Confirmed refresh expiry-anchor correction / #122 audit

- A new reproducer FAILED against the prior implementation: fake Close advanced
  clock by ten minutes and ExpiresAt became06:10 instead of conservative06:00.
  RFC6749§5.1 lifetime is from response generation, not client Close completion.
- Fixed only IDC attempt timing: validated clock before executor, second clock
  after successful Close, reject backward/invalid/end>=expiry; parse anchored to
  start. The pure parser and exported struct layout remain unchanged. Clock's
  success-path invocation count changes1→2 and is explicitly documented.
- Post-dispatch expiry/time failures retain ExecutorInvoked=true (rotation may
  already have happened); pre-clock invalid/error/cancel are false with0 executor.
  RefreshAfter may already be due, never extends expiry. Trusted same-clock
  semantics are required; this is conservative, not actual server timestamp proof.
- Added Close-delay reproducer and external boundary matrix for prezero/error/
  year/cancel, ending backward/exact-expired/beyond/within; updated existing
  callback-count tests. Fixed stale 'no public API' docs and recorded a scoped
  audit of rotation omission, extension fields, secrets and real-service gaps.
- Final official cloud Go1.26.2, cached dependencies/live disabled: focused IDC
  race x3 passed1.055s; full repository race passed(pigo30.711s, others passed/
  cached); vet/gofmt/diff passed. Independent child confirmed defect and static
  correction review, no separate test run. No CI/master merge/deploy/live calls.

## 2026-11-02 — Explicit successful IDC omission retention (draft)

- Sources: official AWS CreateToken optional refreshToken and RFC6749§6 optional
  replacement. Added separate RefreshKiroIDCWithOptions and controlled
  WithKiroIDCRetainMissingRefreshToken; zero/duplicate option rejects before any
  callback. Strict old entry and no-option behavior/config layout remain unchanged.
- Only fully validated successful responses with genuinely absent refreshToken
  retain the exact request-token snapshot. Explicit null/empty/duplicate/invalid
  or transport/Close/clock/expiry failures still zero-return. Explicit returned
  token wins even if identical; RetainedRefreshToken reports provenance only.
- No source manager/lock/cache/storage/login. Caller must serialize same-generation
  refresh across processes and fence late results against the actual generation;
  a failed/unknown attempt never proves old-token validity or retry safety.
- Three original external test functions compare strict/no-option/opt-in field
  cases and late failures, no-callback invalid options, and16 independent fake
  tokens concurrently with no global state. This is not same-token concurrency
  safety. Independent child static review found no blocker; existing docs updated
  to distinguish default strict path from new explicit retention option.
- Actual official cloud Go1.26.2/cached dependencies/live off: focused response/
  attempt/public/retention race x3 passed1.064s; full repository race passed
  (pigo30.456s, others passed/cached); vet/gofmt/diff passed. Reviewer did not
  independently execute. No real account/service/CI/master merge/deployment.

## 2026-11-02 — Offline desktop refresh request subset (draft)

- Pinned community oauth.ts dd93f2e endpoint constant/desktop branch supplies
  POST prod.<region>.auth.desktop.kiro.dev/refreshToken with JSON refreshToken.
  This is not official public API guarantee or proof of service-use permission.
- Independently implemented internal constructor, bounded safe hostname shape,
  asserted profile scope, explicit UA/token/context/escaped-byte budget. No default
  desktop impersonation, arbitrary URL, IDC secrets, bearer header, executor,
  discovery/login/CLI/desktop launch, persistence or real service request.
- Three original tests cover exact URL/method/headers/one body field, escaped byte
  budget, redaction, invalid inputs, cancellation and value snapshot ownership.
  Secret body must not be logged/redirected; GetBody=nil not transport enforcement.
- Actual official cloud Go1.26.2, cached deps/live off: focused desktop request
  race x3 passed1.036s; repository race passed(pigo30.714s, others passed/cached);
  vet/gofmt/diff passed. Independent child static review no blocker, no independent
  execution. No CI/master merge/deploy. Desktop attempt remains next separate step.

## 2026-11-02 — Single injected desktop refresh attempt (draft)

- Stacked on #125; exact pinned desktop family, no official API guarantee.
  Connects explicit request to shared bounded JSON/HTTP reader and existing desktop
  parser; no new network client, login, token discovery/source update/persistence.
- Preflight/start-clock before executor; one explicit invocation; successful Close
  before end-clock/parser. Anchors expiry to start, rejects rollback/exact-expiry.
  Bool means executor invoked, not sent/receipt/retry safety. Every returned failure
  after invocation is true+zero result, including profile mismatch/Close/time.
- Returned profile must match asserted scope; absence is not account proof.
  Rotation absence retains exact prior token under existing desktop semantics;
  null/empty reject and explicit rotation wins. No same-generation source locking.
- Three original table-driven tests cover exact body/snapshot/scope/rotation/
  Close-delay expiry, profile mismatch/null, token null/empty, transport/redirect/
  headers/length/budget/Close/cancel/clock/expiry failures and preflight no invocation.
- Official cloud Go1.26.2, cached deps/live off: focused desktop attempt race x3
  passed1.039s; full repo race passed(pigo30.585s, others passed/cached); vet/gofmt/
  diff passed. Independent child static review no blocker, not independent run.
  No real credential/service/desktop/CI/master merge/deploy operation occurred.

## 2026-11-02 — Explicit caller-owned public desktop refresh (draft)

- Stacked on #126; public RefreshKiroDesktop config supplies all scope/token/UA/
  budget/time/executor inputs. Opaque result and typed ExecutorInvoked error carry
  no implicit source/cache/login/store. Scope/retention are not identity/validity
  guarantees. The community endpoint is not an official third-party API promise.
- Three original external tests cover actual wrapper fake wire, omission/rotation/
  explicitly returned same token provenance, profile/expiry, secret getters/copies,
  fmt/JSON/zero/errors.As, no-dispatch and post-dispatch unknown failures and Close.
- The added same-token test initially had an incorrect expected NEW value and
  failed; corrected only that test expectation. Production parser correctly
  returned the explicitly supplied old value with retained=false throughout.
- Final official cloud Go1.26.2/cached dependencies/live off: focused public
  desktop race x3 passed1.041s; full repository race passed(pigo30.858s, others
  passed/cached); vet/gofmt/diff passed. Independent child static review found no
  blocker, not independently executed. Prior pre-final runs are not final passes.
- No real service/account/desktop/credentials, CI dispatch, master merge or deploy.
  Caller controls generation serialization and must prohibit retries/redirects/
  secret logging; arbitrary callback behavior remains trusted/cooperative.

## 2026-11-02 — Caller-owned refresh/runtime handoff and convergence (test-only)

- Stacked on #127; no production change. Both public IDC/desktop refresh APIs feed
  a caller-authored expiry-check Credentials callback into public registration/
  StreamSimple. Synthetic frames/fixture helpers only support data construction.
- Six scenarios assert access only in Authorization, no access in JSON or other
  headers/URL, no refresh/client secrets in runtime URL/body/headers; wrong scope
  and exact expiry suppress runtime. Valid-then-expired second request does not
  renew implicitly. One refresh only; registration invokes no source or executor.
- Independent child review found a coverage wording gap, not a production leak:
  added explicit non-Authorization access-header/URL assertions and corrected the
  helper description before final tests. No concurrency blocker found.
- Final official cloud Go1.26.2/cached deps/live off: focused handoff race x3
  passed1.041s; final repository race passed(pigo30.588s, others passed/cached);
  vet/gofmt/diff passed. Independent review was static, not separately run.
- Read-only upstream main rechecked06:43UTC: stilldd93f2e/v0.12.3 committed
  2026-10-29T22:21:36Z. No new main delta. Existing tag-list gap is not hidden.
- Added convergence review: connected APIs/test limits, live/identity/executor/
  raw-persisted-history/IdP/extension gaps, and integrated review before further
  features. No real service/account, source store, CI/master merge/deploy.

## 2026-11-02 — v0.18.0 integration and release validation

- Integrated the original heads of 91 open PRs from the Kiro and runtime stacks.
  Reconciled the Kiro retry formatting branches and the earlier adapter design.
- Review reproduced three defects. Kiro now checks the original conversation
  before a generic clone can lose content, Agent records context usage only
  on successful completion, and Codemode copies JSON without invoking an
  inherited descriptor getter. Added regressions through the public entry points.
- Windows amd64, Go 1.26.4, live flags off. Root and examples passed uncached
  race tests, vet and module verification. The external ToolCall compatibility
  probe passed. The Codemode prelude suite passed all 30 cases in both Node VM
  and the pinned QuickJS WASM runtime.
- Updated package and examples versions and documented the AgentEvent and
  ToolCall migration points. Kiro endpoint and account behavior remain unverified.

## 2026-11-03 — opt-in in-process receipt compatibility foundation

- Based on v0.18.0 master, independently of the incompatible #144 struct-field
  additions. Preserves old public layouts, Invoke, execution JSON and persistent
  formats; positional literal regressions cover the affected API surfaces.
- New direct Agent/Codemode wrappers return a bounded, separate host receipt
  handle. Central per-body reservation/sealing covers static/dynamic children,
  cancellation, panic and output-hook/projection failure. No report means
  unknown; pending calls remain observable after a canceled caller returns.
- Actual temporary-file commit test retains commit through hook failure; missing
  capture refuses before file I/O. Real Agent and checkpoint runners reject
  nested capture before receipt-required tool bodies, not before their own
  model calls or persistence bookkeeping. No automatic retry or write defaults.
- Offline Go1.26.2: full root tests and vet passed; Agent, Codemode, native adapter
  and collector race tests passed, including independent review. No CI, live
  service, local user computer, Eino dependency or deployment was used.
- Deliberately not a full #144 repair: no model-loop/session/checkpoint receipt
  persistence, JS receipt projection, restart recovery or write-stack replay.
  #144 and dependent write-tool merge blockers remain pending separate phases.

## 2026-11-03 — session-backed direct receipt calls (phase 2)

- Adds an explicit single-use direct-call binding over #150, not a model-loop
  journal or checkpoint extension. Old public types, runtime payloads, headers
  and JSONL batches are unchanged. No write-tool-stack migration or defaults.
- Atomic intent and final pairs each preserve legacy Pending:true. New reads
  validate scope/epoch, branch/head, fence/intent IDs, phase and bounded facts.
  Pending histories refuse execution after restart. Only the original live
  handle can be finalized; no replay, reset or caller-invented effect receipt.
- Tests cover real file commit/hook failure, Codemode child effects, lost ACK
  before/after execution, authorization changes during permission and storage,
  concurrent binding CAS/Finalize, fork, compaction, bounds and malformed pairs.
  Existing torn-tail repair can trim a partial final; surviving intent remains
  fenced. A newline-terminated corrupt batch is rejected instead.
- Actual current-writer/baseline-5dcf3c4-reader probe passed: old JSONL reader
  browses both custom receipt payloads, old PrepareRun returns ErrInterrupted.
  New reader also accepts valid legacy runtime history. This is read
  compatibility, not permission for unaware old runners to resume new writes.
- Offline cloud Go1.26.2: full root tests/vet and five relevant race packages
  passed; independent review and receipt-focused race passed. Actual checkpoint
  nesting test rejects this mode before business/receipt I/O, while accurately
  allowing checkpoint's own prior persistence bookkeeping.
- Limits remain: effects and log append are not one transaction, pending intent
  lacks live partial facts, durability follows Storage, and crashes may need
  external investigation. #144/write stack, model-loop receipt persistence and
  checkpoint recovery remain separate blocked work. No CI/live service, local
  user computer, extra dependencies, merge or deployment.

## 2026-11-03 — opt-in non-persistent model receipt runs (phase 3)

- Adds Runner.RunWithReceipts without changing old public layouts, snapshots,
  events, Invoke or journal formats. A private mode parameter reaches the loop;
  no inheritable context grant can turn legacy nested execution into this mode.
  Legacy Runner/Engine and checkpoint entries block capture; non-nil journals
  are rejected before a new receipt run starts. No durable model recovery added.
- Registration closes in the actual runner goroutine before done, while pending
  host/child bodies retain their original handle until they really exit.
- Error scheduling is intentionally unchanged. A regression actually appends to
  a file twice after a committed first-call error: the model can call again and
  both receipts survive. Capture is not a retry barrier, idempotency policy or
  automatic write safety. Host policy remains separate, not implicitly granted.
- Offline cloud Go1.26.2: full root tests/vet, relevant six-package race and
  independent review/race passed. Tests include real file/hook/panic/cancel,
  dynamic model turns, cumulative capacity, permissions, Codemode late bodies,
  nested legacy/checkpoint rejection and concurrent same-Runner handle isolation.
- Temporary composition with #149 filesystem production code showed a small
  migration: require capture before create/replace/edit I/O, report immediately
  after publication and remove #144 LocalEffect fields. Five integration race
  tests passed through real model/Codemode/session direct paths. This experiment
  did not port the entire old filesystem test suite or docs, and is not a
  published filesystem migration or permission to merge that stack.
- Model session/checkpoint persistence and write-stack replay remain separate;
  no large recovery framework, defaults, dependencies, CI, user-local computer,
  live model, merge or deployment was introduced.

## Compatible filesystem integration (2026-11-03)

- Reintroduced the complete #149 filesystem package on #152 without #144's
  incompatible public fields. Production migration changes only the three write
  entry guards and shared post-publication receipt reporting. Core defaults,
  dependency manifests and CI workflows remain unchanged.
- Preserved all original 80 tests and two examples; migrated commit assertions
  to actual immutable host receipts. Added five model/Codemode/direct-session/
  legacy-entry integration tests and documented the superseded PR topology.
- Offline Go1.26.2 full root tests and full root race passed, as did vet,
  examples tests, module verification and Windows/Darwin test compilation
  (compilation is not runtime/platform support). Independent fstools race passed.
- Historical unkeyed public struct literals compile. A real create_file call
  persisted via the direct session binding was reopened by the old baseline:
  it browsed both raw receipt payloads and refused continuation with ErrInterrupted.
- Review caught a potentially vacuous legacy edit guard fixture; it now uses a
  valid existing source, while replace uses different existing content. Both
  assert refusal and unchanged bytes. Permission/socket fixtures may skip under
  restricted OS privileges; no privilege bypass or external service was used.
- Nonpersistent model operation and repeated-call risks remain explicit. No
  model journal/checkpoint recovery, automatic retry safety, merge, CI,
  deployment, user-local execution or Eino dependency was introduced.

## Explicit host-executor tool adapters (2026-11-03)

- Added opt-in run_command/run_python factories in agent/exectools. They accept
  trusted host functions, never discover/start a process or install a runtime.
  Only bounded args/source are model-controlled; backend, tenant, environment,
  filesystem/network and actual resource/termination policy remain host-owned.
- Require capture/current permission before dispatch; recheck before output.
  Synchronous deadlines request cancellation, not kill/reap guarantees. Shared
  bounded stdout/stderr writers seal on return/panic, discard excess without
  accumulating it, and safely encode invalid UTF-8/control bytes with flags.
  Nonzero exits preserve bounded Agent diagnostics with IsError; Native keeps
  its existing rejection contract. Backend errors expose only safe messages.
- No inferred commit on start/success, no retry or sandbox claims. Explicit host
  reports survive downstream failure. No presets, old structs/Invoke, runtime
  scheduling, dependency manifests, persistence formats or CI workflows changed.
- Mock/public API tests cover strict raw and host arguments (including null,
  case aliases and duplicate keys), budgets, concurrent output/tenant closures,
  late writes, cancellation/deadline versus noncooperative body exit, explicit
  commits through error/panic/hook/validation, Native leaf policy and model runs.
- Offline Go1.26.2 full root tests, relevant six-package race, vet, module verify,
  historical unkeyed literal compilation, Windows/Darwin test compilation and
  independent mock race/review passed. Cross-compilation certifies no backend.
- Corrected receipt documentation's pre-#153 migration-status sentences. No
  actual shell/Python backend, external service, install, live model, CI,
  user-local execution, merge or deployment was performed.

## 2026-11-03 - User-local PR review and v0.19.0 preparation

- Execution was verified on the user's JACKIE-LAPTOP Windows host. The desktop
  project inventory identified V:\gitdownload\pi-go as local; that original
  checkout was clean and remained unchanged. Work used an isolated checkout in
  the Codex task directory and the host's existing WSL2 distribution.
- Reviewed #150 -> #151 -> #152 -> #153 -> #154 at their current heads, plus
  independent docs #138/#142. #153 replaces #139-141, #143 and #145-149;
  #144 is excluded. Root and agent AGENTS.md were read; no .agents directory
  exists in this repository.
- Local codex review found one concrete regression: receiptcapture.Block(nil)
  panicked before the Engine's existing context normalization. All five public
  Engine entry cases reproduced it. The fix preserves non-nil contexts and
  normalizes nil before applying the block. Five regression cases now pass.
  A focused local codex re-review found no actionable issue; its own test attempt
  was blocked by its read-only sandbox, so the tests were run separately below.
- The fix was pushed to #152 as 9906351d580fb2651df50d714bd6fd56f3d5ca84.
  The local integration carries the identical patch as 0f3bc31.
- Windows Go1.26.4: uncached full root tests, root vet and module verification,
  examples tests/vet, explicit compat_toolcall and external historical positional
  literals passed. After the fix, Agent/collector/checkpoint/Codemode/session
  tests and target-branch Agent/collector vet passed again.
- Local WSL Linux Go1.26.2: uncached full root race, full root vet and examples
  race passed. After the fix, all Agent/Codemode/collector packages passed race
  again. Locked dependencies came from existing Windows/WSL caches; no module
  versions were changed for setup. All live-service flags stayed disabled.
- A real new direct-call API wrote a file and JSONL receipts. The actual v0.18.0
  baseline then opened the log, browsed both receipt records and returned
  ErrInterrupted from its old PrepareRun. Old positional literals built with both
  baseline and current source. PR #142's exact new configuration compiled and
  constructed inertly without starting an MCP server.
- v0.19.0 notes, package version and examples pin are prepared. CLI/provider
  and examples tests passed after the version changes; the Windows CLI built
  successfully and reported pigo 0.19.0.

## 2026-11-04 - Reviewed stack integration for v0.19.0

- After the user's explicit confirmation, #150, #151, #152, #153 and #154 were
  merged in that dependency order, followed by independent docs #138 and #142.
  Stacked PRs were retargeted to master only after their prerequisites merged.
  Merge commits preserve the original histories, including the #152 fix.
- Master ee1061b27e230f3a757067b8d8291da868e8e069 has exactly the same file tree
  as the locally reviewed and tested integration before its version bump.
  No PR Approval was submitted. #144 and the superseded filesystem PRs were
  not merged; OCAI was outside this task.
- The release follows the existing five-platform CLI archive, bundled-license
  and SHA256SUMS convention. Archive building and final remote verification
  must use the merged release commit; a locally prepared version is not itself
  a published release or a downstream dependency upgrade.

## 2026-11-05 - Open filesystem and receipt PR review

- Reviewed #139–141, #143–149 against the v0.19.0 integration. #153 already
  contains the nine filesystem proposals. #150–152 provide the receipt API
  used by the integrated tools. The corrections below apply to that implementation.
- Reject duplicate and incorrectly cased filesystem argument names before
  execution. A raw read request could previously select the second of two
  different paths. A staging-time permission denial now reports that the
  destination was not published; a failed destination syscall remains uncertain.
- Bound Codemode local and remote status fields before recording or forwarding
  them. Agent, Codemode and its native adapter preserve typed-nil tool failures
  and their receipt facts without dereferencing a missing error payload.
- Windows Go 1.26.4 passed the offline root module tests and vet. WSL Linux Go
  1.26.2 passed race tests for agent, fstools, codemodetool, codemode and
  agent/session, including Linux publication regressions, and vet for the
  agent and codemode package trees.

## 2026-11-05 - Local SuperAgent prototype in the pi-go module

- Added `superagent.SuperAgent` and `cmd/pi-superagent` to this repository. The
  coordinator uses Pi's existing Runner for routing and per-task worker runs,
  and session JSONL storage for event admission, subscriptions and snapshots.
- Verified separate task histories, cross-source follow-up, admission deduplication,
  report replay and continued stdin service while workers run. Abruptly terminating
  a worker process leaves an interrupted event on reopen. No automatic replay of
  an already-started call is attempted.
- Windows Go 1.26.4 root tests and vet passed with live-model flags off. WSL
  Linux Go 1.26.2 race passed for the new package and command. Built and ran
  the Windows CLI offline. Production messaging connectors, external watchdog
  and remote execution are outside this local prototype.

## 2026-11-05 - SuperAgent tool outcomes and recovery review

- PiWorker uses the receipt-aware Runner and waits for admitted executors to
  exit, including late Codemode children. Reports distinguish a completed model
  run, a length-limited answer and a run that ended after tool errors. PiRouter
  rejects partial/failed decisions and honors the provider stream veto hook.
- A started worker with an uncertain result fences its task. Previously admitted
  follow-ups are blocked, including late attachments. Trusted reconciliation
  names the exact cause event and records a note; only fresh instructions can
  resume work. Offline reconciliation does not dispatch queued events.
- Reports retain host-reported local commits independently of tool success.
  Raw callback errors are available to the current host through FailureCause.
  CLI returns the journal error if its terminal write fails with stdin open.
- Verified real Linux create_file publication followed by a rejected result,
  persistent receipts, blocked follow-up after a process kill following an
  external write, and Windows byte-lock failure during the final append.
  Windows offline root tests and vet passed. Linux race passed for superagent
  and its CLI. Rebuilt the local Windows EXE and ran the offline demo.

## 2026-11-05 - Live SuperAgent task control

- Added run-targeted steering and cooperative cancellation, and live task
  subscriptions. Targets use task ID and the source event identity so an old
  command cannot steer or abort a later invocation. PiWorker polls steering
  through its native receipt-aware Runner hooks; queued controls settle as
  delivered or undelivered. Progress carries bounded, task-scoped phase updates.
- The local JSONL CLI supports status, steer, abort, subscribe and unsubscribe
  on the running process. A control error is reported for that frame. Steering
  responses correlate admission and delivery. EOF drains outstanding receipt
  responses before the final state is printed.
- Verified native one-at-a-time and all steering delivery, ordinary queued
  follow-ups, other-task isolation, late local commits after abort, review
  fences, stale targeting, slow readers, unsubscribe and full-duplex CLI I/O.
  Windows offline root-module tests and vet passed. WSL Linux race passed for
  superagent and cmd/pi-superagent. Built the Windows EXE and exercised the
  local demo and interactive control protocol without provider calls.

## 2026-11-05 - SuperAgent review fixes and Agent parity

- Reproduced the duplicate-path write using a local Responses server, the
  native receipt-aware Runner and Linux `atomic_replace`. The Agent now
  rejects an executable model batch with ambiguous wire arguments before
  dispatch. Google and Mistral also retain the original argument object for
  this check. All eight filesystem tools validate direct raw and parsed inputs.
  The regression checks both file contents and zero receipts, plus a successful
  one-path replacement.
- PiWorker counts top-level completions against the model's requested calls.
  Nested success and failure cases cover both `Terminate` and `FinishTurn`,
  including parent-linked commit receipts and the resulting review status.
- Failed and aborted Pi runs retain their accepted task transcript and
  delivered steering. The journal stores the failure status and receipts
  alongside that snapshot. Regression tests cover reopening the journal,
  operator reconciliation, a fresh follow-up, and progress callback failure.
- Windows offline root-module tests and vet passed. Linux race tests passed for
  agent, agent/fstools, internal/jsontext, pkg/pigo, superagent and cmd/pi-superagent.
  Rebuilt the local Windows EXE and ran its offline demo through IDLE.

## 2026-11-05 - Embedded SuperAgent controls and remaining review fixes

- The CLI dispatches input independently of stdout. Its ordered frame queue
  spills to OS temporary files during backpressure. A real tool regression
  blocks stdout with 300 status requests, aborts before file publication,
  and lets another task complete before output resumes. Broken-output cleanup,
  initial subscription progress at EOF and steering receipt delivery after a
  terminal journal write failure have separate coverage.
- Direct Go calls also cancel the worker with an unread progress subscription.
  Completed workers expose a finalizing phase until their report is committed.
  Canceling a subscription immediately frees its slot. Added an executable Go
  package example and made service embedding the first documented entry point.
- New tasks persist independent provider session IDs. Old journals retain
  their original provider affinity. PiWorker restores the selected model with
  current host configuration and routes JSON-shaped steering as ordinary text.
  Linux filesystem publication now releases staging before classifying a host
  permission panic, including a typed-nil error.
- Windows offline root-module tests and vet passed. Linux race tests passed
  for agent, agent/fstools, superagent and cmd/pi-superagent. The offline CLI
  demo reached IDLE. Changes are local.

## 2026-11-05 - SuperAgent library development plan

- Added [the staged development plan](superagent-development-plan.md) and
  linked it from the package README. It maps PDF sections 2–7 to nine
  milestones with dependencies, implementation boundaries and acceptance tests.
- The first executable slice connects a Worker report to the resident Router
  and a durable host reply. Unsolicited discovery of new business work and
  speculative execution are deferred. Recovery of authorized work and
  independent Watchdog supervision remain in scope.

## 2026-11-05 - Same-chat and snapshot optimization integration

- Combined draft #160 at `4670b5f` and all three #161 commits ending at
  `420209a` on an isolated branch targeting #160. Original branches and their
  #159 shared base remain unchanged and unmerged.
- Terminal correction evidence reads the same validated decoded snapshot;
  replay still checks saved bytes, and main/task/control authority boundaries
  remain intact. Added before-replay and read-only evidence assertions.
- Remote Go 1.26.10 offline tests/vet, full race, examples, repeated snapshot
  and correction recovery tests, two-task acceptance and original benchmarks
  passed. Independent review found no blocker. No CI, live provider, local
  computer, extra billed task, merge or deployment was used.
- Exact inputs, verification scope and limitations are recorded in
  [the integration report](superagent-m2a-snapshot-integration.md).

## 2026-11-05 - SuperAgent shared-state lease slice

- Based on M5a draft #169, added optional same-host SQLite domain leases and
  fenced coordinator append. Existing JSONL APIs and the single coordinator
  scheduler remain unchanged. Driver selection and remaining M6 scope are in
  [M6a](superagent-m6a.md); this is not multi-host or production validation.
- Read-only locked JSONL snapshots reject torn tails without repair. Atomic
  import retains legacy single/batch records, task/provider/delivery identities,
  subscriptions, private snapshots, reply attempts and external-effect review.
- Offline full tests, vet, full race, storage and integration race repeated 20 times,
  external examples tests/vet passed on Linux amd64 Go 1.26.10. Real subprocess
  contention, kill/recovery and SIGSTOP/takeover/SIGCONT fence old writers.
  Independent review's URI space-escaping finding was fixed and re-reviewed.
- No live provider/platform, production DB, user-local task, manual CI, merge or
  deployment. Shared files require a trusted private local directory. External
  effects still need exact-operation evidence; lease fencing cannot undo them.


## 2026-11-05 - SuperAgent fixed-device protocol slice

- Based on draft #170's exact tree, added optional host-authenticated fixed-device
  backend protocol with durable request identity, acknowledgments, query/stop,
  monotonic epoch fences and non-replaying restart. See [M7a](superagent-m7a.md).
- Two independent subprocess devices cover request/response loss and process
  death after effect before acknowledgment. Native Pi/M4/M6 integration covers
  new Worker input while waiting, coordinator replacement, review/quota retention
  and one original-call completion. Device credential canaries stay off the wire
  and out of model, snapshots, coordinator log, replies and device registry.
- Independent review fixes preserve receipt fingerprints across regressions,
  reject impossible replay transitions and persist restart uncertainty correctly.
- Explicit Create is provisioning only; Open never recreates missing state. No
  real devices, user computer, model/provider, new access credentials, extra paid
  execution, manual CI, merge or deployment. This is not fleet scheduling,
  device-global durable quota, a persistent runner or power-loss validation.
- Final Linux amd64 Go 1.26.10 root readonly tests, vet, full race, device race
  x20 and separate examples tests/vet passed. Optional full module inventory
  could not complete with GOPROXY=off because some indirect-module metadata is
  uncached; no dependency versions changed and no manual CI was requested.


## 2026-11-05 - SuperAgent read-only Watchdog slice

- Based on unmerged draft #171's exact tree, added independent diagnostic
  session/model memory and injected clock, with a persistent bounded patrol
  cursor and atomic evidence/recheck records on the existing fenced writer.
  See [M8a](superagent-m8a.md). No retry/cancel/send/new-task actions are exposed.
- Normal slow work, queue waiting, live tools, explicitly observed device
  disconnection, suspected model loops and review barriers remain distinct.
  Uncertain external effects keep review; stale results are historical only.
- Failing tests preceded implementation. Independent review corrected goal
  provenance, reconciled-ready handling, numeric model-memory fidelity, settled
  task classification and strict replay memory/source validation.
- Fake-clock, controllable-model, restart/cursor, append failure and actual
  sharedsqlite epoch-takeover fixtures are included. No provider/real device,
  user computer, extra paid execution, manual CI, merge or deployment was used.
- This is the read-only M8a slice, not an authorized repair executor, independent
  out-of-process control plane, automatic notification or full M8 completion.
- Final Linux amd64 Go 1.26.10 readonly tests, vet, full race, Watchdog race
  x20 and separate examples tests/vet passed. Optional full module inventory
  remains blocked by uncached indirect metadata with GOPROXY=off; dependencies
  are unchanged. Final independent rereview found no remaining blocker.


## 2026-11-05 - SuperAgent offline evaluation baseline slice

- M9a is stacked on unmerged draft #172's exact tree. Added a deterministic
  300-delivery/20-request experiment with separate expected routing and observed
  ledgers, simulated timing/budgets, five repetitions and a checked-in compact
  baseline covering full-result SHA-256. See [M9a](superagent-m9a.md).
- Two structural scheduling surrogates are implemented; two single-Pi prompt
  baselines and the pre-M1 historical baseline explicitly remain missing.
  Real model calls are zero and tokens are null, not estimated usage.
- Fixed-service Router load sweep covers 1/5/10/20/40 events per virtual minute,
  maximum batches 1/8 and five repeats. The synthetic bypass fixture reduces
  scripted calls but shows no completion latency improvement.
- Actual runtime tests separately cover 300 valid Submit attempts, input/report/
  reply identity, failure isolation, worker results, journal reopen deduplication
  and legacy Open compatibility. These are not wall-time model benchmarks.
- Independent review identified zero-stop event scheduling and correctness
  scoring gaps; both have regression coverage. No production runtime or journal
  format, dependency, provider configuration or default behavior changed.
- No user computer, live service/model/device, credentials, extra paid execution,
  manual CI, merge or deployment was used. This is not final M9 acceptance.
- Linux amd64 Go 1.26.10 readonly full tests/vet/race, focused evaluation race
  x5, separate examples tests/vet and deterministic CLI baseline checks passed.
  Final independent review found no remaining blocker. PowerShell was not
  available on this cloud verification host; no Windows validation is claimed.


## 2026-11-05 - SuperAgent batch/background composition acceptance

- Inspected draft #173 exact HEAD/tree before implementing the M4a deferred
  batch-main item. M6a already exposes BatchRouter plus Background through
  OpenMainJournal. Direct integration tests passed without a production change;
  no reproduced runtime defect or new constructor is claimed. See [M4b](superagent-m4b.md).
- Added public combined-constructor coverage for ordered mixed backlog and
  reversed decisions, original Worker/provider/delivery identity, private output,
  stop plus late commit, authorization/quota/stale capability and unknown barriers.
- Native Pi protocol acceptance now runs in single and batch main modes. Real
  same-host SQLite takeover covers held inference, stale-owner fencing, exact-ID
  backend recovery, no Start replay and terminal reopen deduplication.
- Corrected the outdated plan and M4a limitation; durable remote execution still
  remains out of scope. Production code, journal format and dependencies unchanged.
- No live model/service/device, user computer, Codex/extra paid execution, manual
  CI, merge or deployment. Linux-only verification and independent review results
  are recorded in the PR; no PowerShell or Windows execution is claimed.


## 2026-11-05 - SuperAgent public history admission security correction

- Based on draft #175 exact remote HEAD cc3bb8ef / tree bcef2e95. The public
  probe and tests-first single/batch regressions reproduced denied/noise text
  leaking through thread links, trigger JSON and ignored report backlinks.
- One immutable root-admission predicate now protects all history nodes, task
  associations, reports and offered refs. It preserves accepted/model-ignored
  input, authorized fanout, privileged non-noise history and host audit records.
- Regression coverage includes all ignored reasons, direct reference guesses,
  native Pi tools and saved snapshots, paginated graph traversal, cache/cursors,
  duplicate policy changes, reopen and pre-gate journal upgrade. See
  [history admission boundary](superagent-history-admission.md).
- Existing leaked model snapshots/derived content cannot be undone by filtering
  the index. The upgrade note requires trusted-host review of potentially
  contaminated sessions rather than claiming restart sanitizes them.
- Full readonly tests/vet, serialized full race (-p=1), examples tests/vet and
  focused race x20 passed. Independent security review found no blocker and
  passed focused race x3. Initial parallel race and one repeated stream-test
  run hit the unchanged pkg/pigo two-second deadline; base stream x20 and the
  final full race passed. No provider code/test changes hide this sensitivity.
- No journal schema/dependency change, live service/model/device, user machine,
  Codex/extra paid execution, manual CI, merge or deployment. Linux amd64 Go
  1.26.10 only; PowerShell/Windows/macOS execution is not claimed.

## 2026-11-05 - Correct GitHub edited-comment actor binding

- Full-stack review reproduced a rejected legitimate edit on draft #175's tree:
  authenticated editor 7 editing author 8's comment failed the original
  sender-equals-author check. GitHub documents [editing others' comments](https://docs.github.com/en/communities/moderating-comments-and-conversations/managing-disruptive-comments#editing-a-comment)
  and identifies the initiating actor as [sender](https://docs.github.com/en/webhooks/webhook-events-and-payloads#the-sender-property).
- Only supported edited issue/review comments may have distinct author and
  sender. Principal stays bound to authenticated sender; author must independently
  be a canonical positive uint64. Creation/submission equality is unchanged.
- Red regressions preceded the fix. Tests cover both comment types, editor allow/
  deny policy, host intent, spoofed sender/target/object, malformed author, durable
  replay and edited own-message echoes without cross-type ID collisions.
- Independent read-only review and channel tests found no blockers. Linux amd64
  Go 1.26.10 readonly full tests/vet/race, focused GitHub race x20 and separate
  examples tests/vet passed using cached modules with live-test flags disabled.
- The parallel history-admission visibility security fix is not included;
  composition still requires verification. No dependency/journal format change,
  live GitHub/provider/device, user computer, credentials, Codex/extra paid
  execution, manual CI, merge or deployment. PowerShell/Windows/macOS untested.


## 2026-11-05 - SuperAgent optional PostgreSQL journal development slice

- Built M6b on #178 exact HEAD 6292543b / tree 3fd1dd4. New optional
  sharedpostgres implements the existing LeasedJournal without changing the
  scheduler, JSONL or SQLite APIs. The host supplies database/sql, TLS/credentials
  and one-time schema migration; the library opens no DSN or server.
- Post-lock clock_timestamp and final original-grant checks fence owner/epoch/seq
  in one transaction. An independent monotonic deadline cancels ownership despite
  blocked I/O. Unknown or late COMMIT receipts never update cache or retry work.
- bytea imports preserve raw header/LogItem bytes, including legacy batches,
  without repairing or writing the quiesced source. Only absent domains import.
- Offline test-first scripts cover lease timing, rollback, uncertainty, corruption,
  fencing, caller-owned DB and migration. Eight live PG tests are explicitly
  double-gated and were NOT run: no PostgreSQL service was available. Independent
  read-only review found no blocker and passed offline race x5 and vet.
- Real PostgreSQL, independent processes/hosts, TCP partitions and database restart
  remain unverified; keep the PR draft. See [M6b](superagent-m6b.md) and its package
  README. No local user machine, credentials, service, Codex/extra paid task,
  manual CI, merge or deployment; remote Linux Go 1.26.10 only.

## 2026-11-05 - SuperAgent durable local helper development slice

- M4c builds on #179 HEAD ec9bbe6b / exact tree c60213e4. The isolated local
  checkout used an equivalent-tree commit; publication is parented to the exact
  remote HEAD, with the final tested tree compared before branch creation.
- Added optional agent/background/helper: explicit fixed binary/tool registration,
  immutable operation/request/original epoch, durable admission/claim/stop/receipt,
  independent Linux helper processes, and query-only recovery. Existing Local,
  coordinator and device APIs remain unchanged; no dependencies added.
- Test-first missing API failure preceded implementation. Isolated self-written
  subprocesses prove coordinator death without relaunch, helper death remaining
  unknown, duplicate-claim prevention, stop and cancellation-ignoring late commit,
  old-epoch revocation and native coordinator review/completion integration.
- Independent review led to durable stop redelivery, fail-closed corrupt stops,
  terminal-before-stop-notification ordering, tombstone/quota and replay checks,
  escaped receipt size bounds and a bounded native admission handshake. Direct
  forged-record regression cases reject impossible admissions and transitions.
- Only durably observed facts are preserved: Local does not expose synchronous
  call receipts until return, so death before then remains unknown with quota.
  No PID/exit-code/no-effect inference, replay, rollback or detached-body guarantee.
- Full checks, repeated helper race, exact tree and independent review results are
  recorded in the draft PR. See [M4c](superagent-m4c.md). No production service,
  real device, user computer, credentials, live model, Codex/extra paid execution,
  manual CI, merge or deployment. Linux process-crash evidence is not host reboot,
  power-loss, adversarial filesystem or Windows/macOS acceptance.

## 2026-11-05 - SuperAgent GitHub HTTP protocol development slice

- M5b builds on #180 HEAD d4b50e45 / exact tree 3fe26ff3. The isolated remote
  checkout uses an equivalent-tree commit; publication uses the exact remote
  parent and compares the final tested tree before branch creation.
- Optional GitHubWebhook validates bounded raw-body HMAC, unambiguous supported
  events, exact repo/PR targets and independent host actor/intent authority.
  GitHub headers are unsigned: the durable event ID is a raw-body digest, and
  duplicates surface ErrGitHubReplay plus current evidence/original admission.
  Identical signed bodies cannot prove independent event identity or freshness;
  host audit and independent verification remain required. No automatic send.
- Optional GitHubTransport posts only through host client/endpoint/destinations,
  refuses redirects, validates exact 201 comment receipts, respects the later
  rate hint and never creates a token, retries POST or scans to prove absence.
  Unknown outcomes remain fenced across restart; no platform idempotency claim.
- Test-first missing-API failure, real httptest HTTP regressions and independent
  read-only review cover forged/raw-byte/header replays, cross-repo isolation,
  editing actor, grant drift, approved send/echo and lost-ack recovery. Review
  fixed dual-hint early retry and changed-grant replay receipt contracts.
- Full offline validation and exact final-tree evidence are in the draft PR.
  See [M5b](superagent-m5b.md). No real GitHub/GHES, existing credentials, user
  computer, live model, Codex/extra paid execution, manual CI, merge or deployment.


## 2026-11-05 - SuperAgent durable device chain integration slice

- M7b builds on draft #181 HEAD 998760a7 / exact tree 385244ee. It composes
  existing M6a sharedsqlite, M7a HTTP device and M4c helper implementations;
  production code, journal formats, module files and dependencies are unchanged.
- External-package fixtures run only our own endpoint/native test executables
  over loopback. Real endpoint process death leaves the helper alive; both
  registries reopen without dispatch, and recovery observes the original ID.
- Per-owner transports retain their original epoch. Explicit M6 Close/reopen
  takeover rejects all old commands before a replacement device command; native
  pre-effect permission remains bound to the original manifest epoch.
- Lost Start/Stop acknowledgments, faults before/after helper calls, native
  process failure, stop-before-start tombstones and late commits retain the
  existing unknown/review/quota barriers. Direct M7 inspection is read-only;
  the existing M4 replay watcher redelivers its persisted same-ID stop intent.
- Private result canary is produced in helper snapshots but absent from device
  HTTP/registry, coordinator state, Worker inputs, reports and replies. No raw
  result transport, credential-in-arguments guarantee or external exactly-once
  claim is added. Fixtures cover process crashes, not host reboot/power loss.
- Verification commands, exact final-tree evidence and independent review are
  recorded in the draft PR; see [M7b](superagent-m7b.md). No real device/model,
  production service, user computer, Codex/extra paid execution, CI trigger,
  merge or deployment. Real cross-host/TLS/production authority remain untested.


## 2026-11-05 - SuperAgent host-authorized Watchdog refresh slice

- M8b builds on draft #182 HEAD f13027d0 / exact tree d1a10893. Check/RunWatchdog
  remain read-only; a separate explicit host authorizer binds one current finding,
  task revision, original run/delivery and background operation to one Inspect.
- Durable reservation precedes the original backend's exact-ID read. Duplicate
  calls/restart return the same record without repeating Inspect; pending never
  auto-resumes. Atomic result + background facts preserve unknown/review/quota
  barriers and the existing task's single private completion on proven exit.
- New task input, newer finding, changed facts or old runtime invalidate unused
  decisions. Replay compares durable task facts and reconstructed running delivery,
  not process-local counters. SQLite takeover fences late authorization/results.
- Test-first API failure, offline boundary/replay/privacy/concurrency tests and
  external example cover the slice. Independent review identified incomplete
  replay freshness checks; fixed and re-reviewed with direct replay counterexamples
  plus legitimate active-Worker and terminal close/reopen coverage.
- Exact frozen-tree validation and publication evidence are in the draft PR; see
  [M8b](superagent-m8b.md). No Start/Stop/retry/Steer/new task or general repair API,
  real device/model/platform, user computer, Codex/extra paid execution, manual CI,
  merge or deployment. Existing background watchers retain their own contract.

## 2026-11-05 - GPT-6.1 Terra on the OpenAI Responses API

- Registered `openai/gpt-6.1-terra` with text and image input, a 1,050,000-token
  context window and 128,000 output tokens. Its default reasoning effort is
  medium. Explicit off sends `none` and enables temperature and top-p.
  [Model specification](https://developers.openai.com/api/docs/models/gpt-6.1-terra)
- Added standard and above-272K input pricing, including cached reads and
  30-minute writes. Long cache retention sends `prompt_cache_options.ttl`.
  [Pricing](https://developers.openai.com/api/docs/pricing) and
  [parameter guide](https://developers.openai.com/api/docs/guides/latest-model#gpt-6-astra-update-api-and-model-parameters)
- Windows Go 1.26.10 passed the full `pkg/pigo` tests and vet, plus focused
  race tests for Terra and sampling. A local HTTP fixture exercised function
  tools, reasoning, sampling and cache settings through `CompleteSimple`.


## 2026-11-05 - M9b real-runtime serial protocol slice

- Added `internal/runtimeeval` and `pi-superagent-runtime-eval`: actual
  PiMainRouter/PiWorker and single Runner + host subtask queue, four arms with
  identical 12-delivery inputs, one worker slot and request/call budget caps.
- Test-first event/effect/receipt/reply/history conservation; five repeat checks,
  source-scoped duplicates, callback fast paths, completed-journal reopen,
  controlled tool barriers, cancellation and uncooperative-body joining.
- Independent review corrected counter meaning (tasks, worker invocations,
  worker/outer tool calls and effects are separate) and result metadata checks.
- Scripted protocol evidence only, unknown token/cost/latency fields remain null.
  No historical baseline, real model performance, full M9/release acceptance,
  live services, user computer, additional paid work, CI, merge or deployment.
  See [M9b boundaries and reproduction](superagent-m9b.md).

## 2026-11-05 - M6c PostgreSQL coordinator acceptance preparation

- Added five double-gated `TestPostgresCoordinator*` entries on #185's exact
  baseline tree. Real OpenMainJournal plus in-process scripted callbacks covers
  migration boundaries, task/report/snapshot/subscription and outbox conservation,
  expired-lease takeover, unknown reply-claim COMMIT and background late evidence.
- Reused the existing disposable-database fixture, bounded operations and random
  domain cleanup. No runtime, dependency, schema or CI configuration changes.
- No PostgreSQL service was used: these cases compile and explicitly skip.
  Offline suite success is not real PostgreSQL coordinator acceptance. Restart
  means coordinator/journal reopen; ACK loss is injection, not a TCP partition.
- Full offline verification, independent review and exact-tree publication
  evidence are recorded in the draft PR. See [M6c](superagent-m6c.md).

## 2026-11-05 - M9c concurrent actual-runtime load conservation

- Added a separate 300-delivery/280-identity/20-task fixture through actual
  unbatched/batched subscribed SuperAgent and Pi adapters. Sixteen concurrent
  ingress goroutines, four gated native tool bodies, raw reports/receipts/replies
  and private histories are checked against post-execution expectations.
- Fixed virtual tool-gate service is explicitly separate from real runtime
  clocks. Variable batch grouping and script calls are retained as observations,
  not claimed as live-model performance, prompt-policy gains or historical data.
- Added test-first scorer corruption, malformed batch response, whole-run
  cancellation/join and completed-journal replay/conflicting-duplicate coverage.
- No production runtime, provider, dependency, schema or CI changes. Full offline
  checks, independent review and exact-tree publication are recorded in the
  draft PR. No final M9/release acceptance, real services, user computer,
  extra paid execution, CI dispatch, merge or deployment.
  See [M9c boundaries and reproduction](superagent-m9c.md).

## 2026-11-06 - M9d bounded mixed-runtime recovery acceptance

- Test-first follow-up to draft #187's exact tree, using actual unbatched/batched
  Pi main adapters and PiWorker. A separate 35-submission/23-identity/8-task
  fixture retains 30 terminal delivery records, including two-target fanout.
- A settles despite a blocked main model and B tool. Cancellation preserves A's
  late fsynced write and native committed receipt. Six independent requests
  complete while B remains running; the correction appears only in B's history.
- An isolated child exits without Close after A's committed-write/model failure
  and B's committed-write/pre-terminal boundary. Recovery preserves known facts,
  leaves B's unpersisted receipt unknown, blocks old follow-ups, and resumes only
  fresh instructions after fixture-host reconciliation. Exact before/after effect
  evidence and completed reopen reject repeats; corrupted evidence is rejected.
- Independent review tightened actual multi-input batch and exact reconciliation
  checks. Final full offline checks and exact-tree publication are recorded in
  the draft PR. No production API/dependency/schema/CI changes or live services.
  This is bounded protocol acceptance, not continuous-rate performance, full
  M9/four-strategy/release acceptance, or model token/cost evidence. No user
  computer, extra paid execution, CI dispatch, merge or deployment.
  See [M9d boundaries and reproduction](superagent-m9d.md).

## 2026-11-06 - SuperAgent PR merge review

- Reviewed #157–#161 and #163–#188 in dependency order. Joined the original
  #161 and #176 histories at their adapted implementations in #163 and #178.
  Preserved the separate edited-comment actor worklog entry from #176.
- Rejected hidden actions during failed main-input replay and fenced late
  background inspections after coordinator shutdown. The coordinator and durable
  helper now reject invalid arguments before authorization or quota reservation.
- Fixed drive-qualified SQLite filenames on Windows and blocked network/device
  paths. The device client now checks acceptance and native receipt evidence
  before trusting an active or terminal state.
- Repaired the late-commit PostgreSQL fixture to supply a native agent receipt.
  All eight journal and five coordinator cases passed on isolated PostgreSQL
  17.9 and 18.3 instances, both normally and under the Go race detector. These
  runs used one primary at a time and independent client pools.
- Added corrupt-evidence regressions for serial, concurrent, and crash
  evaluation. An empty effect, an extra reply to ignored input, or a reply
  tied to a different decision can no longer pass the corresponding scorer.
- The 256-event durable backlog exceeded the five-second small-fixture guard
  under concurrent test load on Windows. Its drain now has a separate
  one-minute deadline and still checks every terminal event and worker.
- Windows tests covered SQLite process contention and recovery. Linux helper
  and device process suites ran in WSL2. Provider calls, physical devices,
  cross-host failover, deployment, and release publication were outside scope.
- Final Windows Go 1.26.4 root tests and vet passed. Race coverage passed for
  every root package across the full invocation and a final SuperAgent-package
  rerun after fixing the backlog deadline. The earlier full invocation failed
  that deadline and is retained as a failed attempt. The separate examples
  module passed tests, race, vet, and module-graph resolution.
- Dependency activity was checked before merging. pgx v5.11.0 is actively
  maintained and confined to database tests. Its indirect pgservicefile and
  pgpassfile parsers last changed in 2024 and 2023, respectively. They remain
  pinned because the maintained driver uses them, while these tests use
  explicit isolated DSNs. Their low maintenance activity remains a risk.
- All merges use the reviewed head as a guard and compare the resulting Git
  tree with the tested candidate. Commit IDs are used only for merge safety
  and ancestry checks.

## 2026-11-06 - M1d structured public report references

- Confirmed the explicit multi-report M1c gap remained on draft #188. Added
  bounded exact-domain report selections for reply/clarify and coordinator-owned
  citations preserving original status, partial failure, committed receipt and
  review facts. Original single-report fields and transport semantics remain.
- Frozen callback visibility plus durable public-ingress validation reject
  unavailable/hidden/foreign/duplicate identities. No private snapshots or raw
  background output are read. Single/batch, all four Pi main adapters, replay
  boundaries, unknown sends and external Go embedding are covered offline.
- Test-first missing-field compilation failure precedes implementation. Independent
  review corrected batch view lifetime; final checks and exact-tree publication
  are recorded in the draft PR. No semantic claim about generated prose, outbound
  rendering change, real service, extra paid execution, CI dispatch, merge or
  deployment. See [M1d contract and limitations](superagent-m1d.md).
- Publication caught #188 advancing from c55c41d to 13ff33b. Reconstructed and
  verified the exact new base tree, preserved all parallel review changes, and
  retained its failed-entry hidden-action guard using a slice-aware empty check.
  Re-ran full validation and independent review rather than reusing old results.
  The preceding Windows/WSL/PostgreSQL work remains separately attributed.

## 2026-11-06 - Keep database integrations host-owned

- Applied the requested AI-library boundary before the aggregate stack enters
  master. Removed the PostgreSQL implementation, schema, gated tests, pgx and
  its parser/pool dependencies from the root module. Historical M6b/M6c reports
  are explicitly superseded by this boundary.
- Exported the existing Journal contract and embedded it in LeasedJournal.
  Hosts can implement their own database persistence and supply it through
  OpenMainJournal, with public session types and explicit ownership semantics.
  The bundled SQLite adapter supports same-host local-disk coordination.
- Replaced #186's PostgreSQL acceptance scope with a SQLite regression for a
  durable reply claim whose acknowledgement is lost. It preserves the original
  attempt, refuses repeat sending and verifies recovery without Worker replay.
  The other coordinator scenarios already have SQLite/neutral coverage.
- Root module enumeration and all-package test dependencies contain no
  PostgreSQL drivers. The separate Mattermost example's upstream module graph
  still lists lib/pq; go mod why and compiled-package enumeration confirm that
  the examples do not use it. No example-library upgrade was made.
- Root and examples tests/vet passed, along with SuperAgent/SQLite race tests.
  The new #189 report-reference slice was reviewed against this storage
  boundary and passed focused race tests. Earlier recorded PostgreSQL runs
  describe the superseded candidate.

## 2026-11-06 - Prepare v0.20.0 source release

- Updated the library version and examples module reference to v0.20.0, and
  added release notes for SuperAgent and the host-owned storage boundary.
- Release scope is an annotated source tag only, as requested. No platform
  archives or downloadable binary assets are included.
- Previously started Windows root/examples race tests and vet, Linux root
  tests/vet, and Linux helper/device/SQLite race checks completed successfully.
  No further test runs are required for this metadata-only release change.

## 2026-11-06 - Connect CLI to the persistent main session

- Started from master 74bb8f8, then incorporated the complete v0.20.0 source
  release tree at 7a90824 before final validation. `run` and `demo` now reuse
  `OpenMain` / `PiMainRouter`; no coordinator or storage implementation was
  duplicated. No module changes; root module and compiled-package enumeration
  confirm no PostgreSQL driver. Host-owned Journal/LeasedJournal is unchanged.
- Added stable REPLY frames with host-owned destinations, authoritative report
  references and existing public facts, plus safe MAIN_ERROR observations.
  Explicit, idempotent `ack_reply` acknowledges only direct consumption.
  Neither stdout success nor this read acknowledgement certifies an external
  send; uncertain attempts cannot be cleared by the control.
- Acceptance tests failed first on the legacy CLI's missing replies and missing
  partial-reply-output handling. New tests cover same-chat independent tasks,
  explicit follow-up, stable replay, acknowledgement recovery/boundaries,
  public facts/privacy, partial output, mixed-frame disk spooling, context-budget
  failure visibility and one-way legacy upgrade without changed Worker history.
  Existing exact steer/abort and blocked-stdout tests now exercise OpenMain,
  same-chat isolation and progress-vs-Thread subscription boundaries.
- Offline remote Linux amd64, cached official Go 1.26.10, readonly modules and
  disabled live flags: root `go test -mod=readonly -count=1 ./...`,
  `go test -mod=readonly -race -count=1 ./...` and `go vet -mod=readonly ./...`
  passed. The same test/race/vet checks passed in `examples/`.
  CLI race tests passed 20 repetitions; the new main-session subset also passed
  10 race repetitions. Root runtimeeval race coverage took 257 seconds, not a
  skipped stage. The existing stale-catalog accounting test passed this run;
  its separate correction is not included in this slice.
- Executable offline demo/replay verified two independent tasks, five reports
  and four identical pending replies without transport attempts. Windows amd64
  and macOS arm64 CLI tests cross-compiled; neither platform was runtime-tested.
- Independent review found a Windows-only test assertion issue: FileMode cannot
  prove Unix permissions there. Restricted that assertion to non-Windows;
  reviewer accepted the correction. No unresolved blocking finding. The existing
  Replies snapshot API still copies full history while polling; long-journal
  polling optimization is separate work, not a claimed benchmark improvement.
- No real provider/channel, user-machine access, Codex execution, additional
  billed service, manual CI dispatch, merge or deployment. Migration and
  consumer details: [CLI main-session contract](superagent-cli-main.md).

## 2026-11-06 - Review PR #190 stale-call request accounting

- Reviewed the fixture and dispatch guard: receiving middleware counts tool
  discovery and invocation before handlers, while asynchronous cancellation
  notifications no longer invalidate the already-stale invocation assertion.
  Classified rejection, zero attempts, zero remote dispatch and zero writes
  remain checked. No runtime repair or dependency change was needed.
- Windows Go 1.26.4: the focused regression passed 100 repetitions; the full
  agent/toolset package passed race testing and vet. Live-service flags were
  disabled and module resolution was readonly. Manual CI was not dispatched.
- PR merge is authorized by the user. The reviewed head will guard the merge,
  with resulting tree and ancestry verification before moving to PR #191.

## 2026-11-06 - Review and integrate PR #191 CLI main session

- PR #190 was merged first and its resulting tree and ancestry were verified.
  Updated #191 with the new master, resolving only the appended worklog
  conflict and retaining both records. Reviewed routing, exact controls,
  reply acknowledgement, output staging/replay and legacy migration against
  the existing coordinator contracts; no blocking runtime defect was found.
- Windows Go 1.26.4: root and examples full tests and vet passed. Focused
  CLI/SuperAgent tests and race tests passed. Changed Go files pass gofmt
  after checkout line-ending normalization; git diff --check is clean.
- Compiled and ran the Windows CLI offline: two tasks, five reports, four
  stable replay replies, no transport attempts, and idempotent acknowledgement
  persisted across restart. Temporary executable and journal were removed.
- Opening a legacy journal remains a one-way main-session upgrade. No new
  dependencies or compatibility wrappers were introduced. No live provider,
  external channel, manual CI or release was run; this review did not rerun
  full-root race testing. Merge uses the tested head as its safety guard,
  followed by resulting tree/ancestry and local master synchronization checks.

## 2026-11-06 - Prepare v0.21.0 source release

- Bumped the package version and examples module reference to v0.21.0 for
  the CLI main-session feature merged in #191 and test correction in #190.
  Release notes describe reply consumption, stable replay and the one-way
  legacy journal upgrade. No dependency or runtime implementation changed.
- Reused the integrated root/examples tests and vet, focused race tests and
  Windows CLI executable validation recorded above. Release-specific checks
  cover matching version references, readonly module resolution, compilation
  and diff hygiene; no redundant full-suite run is needed for metadata changes.
- Publication scope is the release commit on master and an annotated source
  tag, pushed together with remote target verification. No GitHub Release,
  binary assets, manual CI or deployment is included.


## 2026-11-06 - Extract reusable SuperAgent task assessment from JZBeacon

- Added PiTaskAssessor, TaskAssessmentInput, TaskCandidate, TaskAssessment and typed workload hints under superagent. One isolated model request selects new, attach, clarify or status using host-offered opaque task IDs and CanAttach eligibility. Strict parsing rejects unknown/duplicate fields, invalid workloads and unavailable tasks; context bounds include the policy, input and tool declaration. No journal, admission, business execution or model-role selection is performed by this API.
- Kept the existing MainRouter, history, task attachment, progress subscription and worker-report APIs as their respective owners. The new assessor copies only static model/reasoning/transport configuration; business prompts, history, tools, resolvers and execution hooks are not inherited. Hosts retain context selection, authorization, persistence and status rendering.
- Moved the generic protocol/cancellation regression coverage out of JZBeacon. Cancellation closes once and waits for cleanup; provider, stream-event, Wait and Close errors retain their causes and always return a zero decision. A terminal event or model ErrorMessage cannot be overridden by a later valid tool call. Added external-package usage coverage and documented the host boundary.
- Validation passed: full superagent race suite, final assessment-specific race regressions after stream-error fixes, go vet ./superagent, formatting and diff checks. Cross-repository validation via a temporary Go workspace passed JZBeacon operatoragent/airelay/services race tests, integration-package vet and the full JZBeacon module build; final understanding/gateway race tests also passed after the last error-boundary change. No paid model or live service calls were used.
- Source changes remain local on codex/superagent-task-assessment. No dependency, package version, committed replace directive, commit, push, tag, CI dispatch or production change. JZBeacon still pins published pi-go v0.21.0; publishing this API and updating that pin are required before a standalone consumer build can use it.


## 2026-11-06 - Review and release SuperAgent assessment as v0.22.0

- Independently reviewed the SDK API/protocol/stream lifecycle and the JZBeacon adapter boundary. Found and reproduced one remaining error-classification defect: assistant error/aborted stop reasons with an empty error message were treated as invalid decision input. The assessor now reports model failure before protocol validation, retaining existing event/Wait/cancellation causes; both SDK and host regressions cover this boundary without fallback or retry.
- Updated the package version and examples module reference to v0.22.0 and added source-release notes. This additive SuperAgent API requires no new third-party dependency and leaves existing coordinators, history, worker progress and report APIs intact. Existing examples retain their pre-existing local module replacement; no replacement was added for the downstream JZBeacon consumer.
- Validation passed on Windows with GOWORK=off and live tests disabled: scripts/test.ps1 (all root and examples packages), full superagent race suite, root go vet -mod=readonly ./... and examples go vet -mod=readonly ./.... The focused terminal-error regression reproduced the defect before the fix, then passed with assessment/public-API/example race coverage. Formatting and diff checks passed. Host failure-boundary regression also passed against the local SDK before publication.
- The user authorized commit and source-tag publication. Release delivery targets the default master branch and annotated v0.22.0 tag together, followed by remote identity and published Go module verification. No GitHub binary release, manual CI, live provider call or production deployment is included.

## 2026-11-06 - M3d main-context compaction and roadmap reconciliation

- Rechecked released master `406e0ed` / v0.22.0, merged development PRs and the
  JZBeacon v0.22.0 pin before choosing new work. Updated the development plan and
  stale README status: main routing, fanout, channel/device protocols and
  Watchdog inspection already exist. Remaining work is separated into bounded
  model context, identity-preserving storage, supervision, evaluation and real
  host acceptance. PostgreSQL remains host-owned; JZBeacon was not changed.
- Added an optional host `MainContextCompactor` to all four Pi main adapters.
  It replaces only a completed prior prefix with explicitly untrusted summary
  context and retains a complete recent turn. The callback gets detached prior
  messages, not current inputs, offers or session settings. Invalid cuts,
  unmatched tools, incomplete decisions, errors, panic and cancellation fail
  closed; successful compaction persists only with the ordinary valid decision.
- Fixed preflight undercount of runner-inserted system/tool declarations and
  added the actual request boundary guard to the plain adapters. Full JSON
  escaping and native history schemas remain counted. Tightly configured old
  budgets may now reject previously undercounted requests; documented this and
  the variadic constructor function-value compatibility detail in M3d.
- Regression coverage exercises all four adapters, retained native tool pairs,
  real history recall, callback mutation/large-number isolation, overflow during
  recall, repeated compaction, single/batch durable replies, original report
  references, review barriers, unresolved delivery attempts, duplicate ingress,
  reopen without repeated work and failed-decision snapshot preservation.
- Passed on remote Linux amd64, Go 1.26.10, readonly module files, live-provider
  and live-example flags disabled:
  - `go test -mod=readonly -count=1 ./...`
  - `go vet -mod=readonly ./...`
  - `go test -mod=readonly -race -count=1 ./superagent/... ./agent/session ./cmd/pi-superagent`
  - Separate examples module readonly tests and vet.
  - Gofmt and `git diff --check`.
- Independent source review and focused tests found no blocking defect; its
  budget-compatibility wording correction was incorporated. Initial broad runs
  encountered missing cached versions and temporary-filesystem exhaustion;
  existing declared modules were fetched from the standard Go proxy and build
  scratch/cache moved to the remote workspace, after which all listed final
  checks passed. No module versions changed.
- This does not compact the journal, prove summary fidelity, automatically
  configure JZBeacon or supply a billed summarizer. No live model, real platform,
  database service, user computer, Codex task, extra paid service, CI dispatch,
  source tag, merge or deployment was used. Windows/macOS execution and full-root
  race testing were not performed for this slice. See [M3d](superagent-m3d.md).

## 2026-11-06 - M6d journal growth and replay baseline

- Added a test-only synthetic custom-Router fixture and JSONL open, detached
  Log-copy and coordinator-restore benchmarks. Fixed 4 KiB message snapshots
  and growing 256-byte-text-per-input snapshots each cover 100/1,000 inputs;
  generation is excluded from timing. No runtime/API, journal format, dependency
  or SQLite adapter changed.
- Completed all 12 benchmark cases with one operation and three repetitions per
  case. At 1,000 inputs the fixed fixture stores 5,099,606 bytes; the growing
  fixture stores 177,530,750 bytes. Growing-fixture median open/Log/restore times
  are approximately 7.75/3.16/5.63 seconds, with restore including Log copying.
  Full run including setup took 133.752 seconds. These are shared-host diagnostic
  samples, not isolated before/after performance, cold-disk or peak-memory claims.
  Raw samples and measurement limits are preserved in [M6d](superagent-m6d.md).
- The identity regression passes: exact serialized header/log, main/Provider
  and Worker state, report/reply identities, actual HistoryRef, duplicate/conflict
  behavior, private-data exclusion and no restore callbacks or journal mutation.
  Final `go test -mod=readonly -race -count=1 ./superagent` and
  `go vet -mod=readonly ./superagent` pass, as do gofmt and whitespace checks.
  Independent measurement/code review found no blocking issue. Prior M3d full
  root/examples validation remains the unchanged runtime baseline; this slice
  does not claim another full-root or multi-platform test run.
- Documented why deleting/renumbering old transitions violates the current
  Journal and public-reference contracts. Future checkpoints require an explicit
  bootstrap/version/atomic-tail contract preserving authority and unknown effects.
  Measurement suggests examining detached-copy reserialization before introducing
  a new format. No log truncation, new backend, real database/provider/device,
  user computer, additional paid execution, CI dispatch, merge or deployment.

## 2026-11-06 - M6e detached custom journal copies

- Replaced whole-log JSON reserialization only for already validated
  custom/lane logs in `agent/session`. Entry/Custom/Lane pointers and raw bytes
  remain detached. Any ordinary message/compaction keeps the original
  whole-log JSON clone; append/replay validation, persistence, locks, IDs and
  wire format are unchanged. No database implementation or module change.
- Differential tests compare every read with the former JSON implementation,
  mutate populated exported fields, and reopen strict JSONL. Both backends
  cover mixed, custom-only, lane-only and custom-to-message transitions,
  including raw JSON, nil/empty values, large numbers and nested tool metadata.
- Compared exact base `101baeaf` with final code, five one-operation samples
  per growth case, with no concurrent validation workload. At 1,000 growing
  inputs median Log is 2,706.459 -> 38.325 ms and restore is 5,731.682 ->
  2,821.949 ms. Log cumulative allocation falls from 1,432,865,968 to
  181,371,936 B/op. Opening validation and disk growth remain unchanged;
  timestamp-varying fixtures, shared-host noise and allocation-versus-memory
  limits are stated in [M6e](superagent-m6e.md), alongside all raw samples.
- Same-state original/final benchmarks cover custom, message and mixed logs.
  A prototype with per-entry JSON fallback regressed ordinary-message costs;
  final code instead preserves the original whole-log fallback. No generic
  message performance improvement is claimed.
- Final root tests/vet, affected race (`agent/session`, `superagent/...`,
  `cmd/pi-superagent`), examples tests/vet, focused regression, both benchmark
  sets, formatting and whitespace checks pass. Independent source/coverage
  and measurement review found no blocker. Full-root race, Windows/macOS and
  real-host validation were not run. No live provider/database service, user
  computer, Codex task, extra paid service, CI dispatch, merge, release or
  deployment.

## 2026-11-06 - M8c intervention follow-up evidence

- Extended eligible Check/RunWatchdog ticks with one-shot observation of due,
  completed interventions. Selection retains original operation/run/delivery
  bindings, is independent of the normal task cursor and emits at most the
  configured BatchSize. It reads committed coordinator facts under the final
  commit lock; no extra backend Inspect/Probe, model call, control, business
  input, reply or external notification is introduced. Pending reservations
  stay unresolved and are not resumed.
- Added detached WatchdogFollowupsSince pagination, durable sequence IDs,
  source labels and conservative review/operation classifications. Public
  task facts exclude activeRun and process counters; host consumers retain
  their per-journal cursor and separately authorized delivery responsibilities.
  Batch size bounds output, not total historical scan work or storage.
- New watchdog_checked_followups records commit ordinary inspection/cursor/
  memory and follow-up evidence atomically, including empty follow-up batches.
  Wall-clock deadlines remain separate from custom diagnostic and lease clocks.
  Old check records can upgrade; older readers reject the new state, and a
  later downgrade to the old check state is rejected. No session format,
  database schema, backend interface or dependency change was made.
- Tests cover due/pending/order boundaries, normal five-task cursor independence,
  callback-time new input, exit facts, immutable request identity, private-data
  canaries, 40-record pagination, active Worker prefix replay, restart dedup,
  cancellation and failed/unknown commits. Full JSONL forgeries preserve valid
  outer storage chains and fail coordinator replay. Actual temporary SQLite
  owner replacement fences the old check, then records one new-owner follow-up.
  A runnable external Go example demonstrates evidence consumption without send.
- Root readonly tests/vet, affected race (superagent/..., agent/session,
  cmd/pi-superagent), separate examples tests/vet and focused repeated race
  pass. After final test additions, root tests/vet and SuperAgent race pass
  again. Formatting/diff and independent source/test/document review pass.
  No full-root race, Windows/macOS, real backend/platform or cross-host
  acceptance is claimed. Details and downgrade boundary: [M8c](superagent-m8c.md).
- PostgreSQL remains host-owned. No user computer, Codex task, extra paid
  execution, live model/database service, CI dispatch, merge, release or deploy.

## 2026-11-06 - M9e asynchronous four-arm conservation

- Rechecked master v0.22.0 and open drafts; no duplicate four-arm async slice.
  Added an internal harness/CLI on #195 with exact M9c 300-delivery phased
  fixture, four worker slots, unbatched subscribed/router-only SuperAgent,
  and two explicitly versioned asynchronous single-Pi host arms. No production
  runtime, API, dependency, database, provider or CI changes.
- Single Pi retains one main Runner and admits background PiWorker jobs;
  worker results later return through actual main result turns. Attachments
  resolve from observed summaries, not expected-work labels. Admission
  acknowledgments and native subtask receipts stay separate from effective
  final outputs. In-memory host state is not durable coordinator parity.
- Runs use identical offered sequences, not equal ingress timing. They have
  no forced four-body waves, fabricated service durations or performance
  ranking. A separate held-body test proves 20 async jobs can be admitted
  while four native tools remain blocked. Whole-run cancellation joins even
  uncooperative bodies. Worker and full tool-body peaks obey the hard cap.
- All four arms passed five repetitions: each conserves 300 deliveries,
  280 identities, 20 task histories, 60 worker invocations/record receipts/
  effects and 60 effective outputs. Actual main/worker script calls are
  120/120 for SuperAgent and 180/120 for async single Pi. Tokens, monetary
  cost and latency remain null; live calls are zero. These are protocol
  accounting differences, not prompt quality or cost savings.
- Retained the complete 6,901,844-byte JSON evidence as a 263,126-byte gzip
  artifact, with a round-trip check, SHA-256 hashes, per-run summary and source
  hashes. No failed or missing repetition is concealed by aggregate counts.
- Independent review fixed concurrency instrumentation, nil-safe failed reopen,
  an initially vacuous correlation test and result metadata checks. Running
  the tightened scorer exposed a wrong assumption that SuperAgent populates
  outer worker-result TaskID; its actual contract uses the nested report.
  The scorer now validates each arm's real contract and rejects foreign IDs.
  Failed development runs emitted no successful suite; all final repetitions
  were rerun on the corrected evaluator. Production behavior was not changed.
- Full root readonly tests/vet and separate examples tests/vet pass, as do
  invalid-repeat CLI failure/zero-output checks and formatting/diff checks.
  Full affected-package race (internal/runtimeeval and the new CLI) passes;
  independent source and artifact audit found no blocker. No full-root race,
  Windows/macOS or real-host acceptance is claimed.
- The original mixed-arrival/cancellation workload, real service-time/arrival
  distributions, model costs and final M9/release gates remain open. Scope,
  evidence and reproducible commands: [M9e](superagent-m9e.md). No user computer,
  extra paid execution, live service, CI dispatch, merge, release or deployment.

## 2026-11-06 - M6f validated replay normalization

- Rechecked unchanged v0.22.0 master and drafts #192–#196. Independently assessed
  preserve-all-identities checkpoints: latest snapshots omit admission-index,
  reply-attempt, history and execution-barrier state; mutable sidecar checksums
  do not prove state derives from the log. Current Journal/JSONL still load
  complete history. Deferred a larger new recovery/cache API and any retention
  policy rather than claiming bounded disk or weakening strict replay.
- Implemented only the measured narrow cost: apply validates structure then
  retains one full-item UseNumber JSON normalization, removing a previously
  discarded normalized Entry copy. Prewrite/full batch preflight, strict disk
  decoding, sync/poison behavior, ownership isolation and returned copies remain
  unchanged. No API, format, sequence, Journal, database or dependency change.
- Differential tests retain the original algorithm for prepared/decoded rich
  custom/message/compaction/lane records, mutation isolation, 22 rejection cases
  including decode-time ToolCall errors, invalid-batch atomicity and changing
  custom marshalers at public append/transaction/read/reopen boundaries.
- Exact same-file strict opening, three baseline and three optimized fresh
  processes: 177,525,225 bytes/2,002 records, identical original and decoded
  Header/Log digests. Median 8.130 -> 5.780 s; cumulative allocation
  3,257,910,080 -> 2,176,020,224 bytes. This is warm-cache opening, not full
  coordinator recovery, bounded storage or peak RAM. Raw samples/helpers and
  a paired reproduction recipe are retained; the large fixture is not committed.
- Five-sample same-input microbenchmarks cover decoded, strict per-line and
  atomic-batch paths for custom/message/mixed at 100/1,000 entries. Corrected test-only
  original batch returned-slice allocation ordering before rerunning every
  batch case; superseded batch rows are excluded and final rows retained.
- Root readonly tests/vet, affected session/SuperAgent/CLI race, separate
  examples tests/vet, formatting and whitespace checks pass. Independent
  source/test/oracle review found no blocker. No full-root race, Windows/macOS
  or real-host acceptance is claimed. See [M6f](superagent-m6f.md).
- No user computer, extra paid execution, live provider/platform/database
  service, CI dispatch, merge, release or deployment. Original journals remain
  complete and old readers retain their existing wire compatibility.

## 2026-11-07 - Publish v0.23.0 source release

- Rechecked remote master at `6ddba1e`, including merged #192-197, and confirmed
  that v0.23.0 was unused. Updated only the package version, examples module
  reference and release documentation. Root dependencies and runtime code are
  unchanged by the release commit.
- Release notes cover optional host-owned main-context compaction, read-only
  Watchdog intervention follow-ups, detached journal reads and validated replay
  normalization. They explicitly state the variadic constructor type change,
  corrected full-request budget accounting and the one-way old-reader boundary
  after the first committed follow-up evidence. No bounded journal claim is made.
- Reused the merged slices' recorded offline tests/vet/affected race evidence.
  Release-specific checks passed on the user-authorized Windows host with
  Go 1.26.4, GOWORK=off and GOPROXY=off: readonly module graphs for root and
  examples; root pkg/pigo and cmd/pi-superagent compilation; examples/mcp-managed
  compilation; matching version references and diff hygiene. These are metadata
  and compile checks, not a repeated application, race or live-provider suite.
- The publication operation is an atomic push of master and the annotated
  v0.23.0 source tag, followed by remote target and published module verification.
  No GitHub binary Release, manual CI, paid service, database or production
  deployment is included. Downstream JZBeacon dependency updates remain separate.

## 2026-11-07 - Host-selected task corrections in PiTaskAssessor

- Baseline: v0.23.0 (`0ebe5120553e124212e5b57f24d2c364144b91e3`). Added
  optional `TaskCandidate.CanSteer` and the `steer` assessment action. The tool
  advertises the action only when a frozen host-offered candidate permits it;
  unknown IDs and candidates without that capability fail closed. Existing
  callers retain their candidate JSON shape and action set.
- The isolated policy distinguishes current-task corrections from new work,
  completed-result follow-ups, status requests and ambiguous references. It
  returns one offered ID and never rewrites the instruction. The host still
  owns the exact execution snapshot, current-authority revalidation and durable
  delivery; classification itself changes no task or coordinator state.
- Local Go 1.26.10 checks passed: `go test ./superagent -run TestPiTaskAssessor
  -count=1`, `go test ./superagent -count=1`, focused TaskAssessor race tests,
  formatting and `git diff --check`. Regression cases cover absent capability,
  multiple tasks, invented IDs, descriptive-text spoofing, caller mutation during
  inference, private protocol fields and legacy JSON omission.
- This is local SDK implementation and synthetic offline validation. Natural
  language model accuracy, downstream host integration and live delivery remain
  separate acceptance work. No push, merge, release, CI dispatch or live service
  call was performed by this change.

## 2026-11-13 - Google thought-signature part preservation

- Compared Pi issue [#11538](https://github.com/earendil-works/pi/issues/11538) with pi-go master `ae4e17f`; pi-go was dropping Google signatures on text, thinking, and tool parts entirely. Google [documents](https://cloud.google.com/vertex-ai/generative-ai/docs/thought-signatures) that signatures stay on their original parts and signed/unsigned parts must not be merged.
- Added opaque signature decoding/replay and signed-part boundaries, including trailing empty-text parts. Added `SignatureOnly` metadata on text/thinking content and Context JSON to distinguish an absent text field from an explicit empty string; unsigned text can still coalesce. No signature is fabricated, decrypted, validated cryptographically, or replayed across provider/API/model identity.
- Regression covers HTTP SSE -> content -> Context persistence -> full replay transforms for trailing empty text, separate signed parts, signature-only parts, thinking boundaries, and parallel tool calls. All six cases (including signed/unsigned/signed text) fail on the original baseline and pass after the fix. Historical signatures already discarded cannot be reconstructed. Older serializers that do not preserve the new marker cannot retain the absent/empty distinction.
- Go 1.26.10: all `pkg/pigo` tests passed under race, `go vet ./...` and `go mod tidy -diff` passed. Full-repository race evaluation was started separately; its result is tracked in the PR. No live model calls, credentials, deployment, or CI dispatch.

## 2026-11-13: Provider response-body cancellation

- Audited upstream pi #11211 against master ae4e17f. Reproduced blocked custom-transport reads after cancellation; bound cancellable response bodies before shared HTTP error buffering and classified Anthropic ordinary/hosted interrupted error reads as aborted.
- Eight cancel/timeout × ordinary/hosted × 200/503 regressions and close-once coverage pass. Full pkg/pigo ordinary tests (16.727s), race (32.710s), and vet pass on Go 1.26.5. No live provider, merge, or deployment. Details: `docs/pi-anthropic-cancellation-audit-20261113.md`.

## 2026-11-13: llama.cpp decode overflow classification

- Audited upstream pi #10885 body and six comments against master ae4e17f. Reproduced missed `Context size has been exceeded.` classification for plain, wrapped HTTP 500, and case-insensitive errors. Added one narrowly worded overflow pattern.
- Regression includes non-error/aborted results, neutral wording, negation and rate-limit exclusions. Full pkg/pigo race (34.277s) and vet pass on Go 1.26.5. Classification only: no new automatic compaction/retry; no live llama.cpp/LM Studio or deployment validation.

## 2026-11-13: Explicit MCP stdio environment isolation

- Audited pi issue #11361 body and both comments. Added opt-in `ServerConfig.InheritEnv`: nil/true keeps inherited environment with explicit overrides; false passes only explicit Env (subject to platform-required os/exec variables). Both normalization and snapshots detach the pointer. No deployed policy changed.
- Synthetic real subprocess test failed isolated mode before implementation and passed after; default/explicit inheritance and override behavior retained. Full mcp race (6.081s) and vet passed on Linux Go 1.26.5. Windows behavior documented but not executed; no real credentials used.

## 2026-11-13: Google cancelled HTTP error-body classification

- Audited pi #12070 body and comment. Go already applies TimeoutMs to the Google request context and has no google-vertex adapter or matching TS retry-pattern layer. Reproduced a narrower bug: non-2xx Google response handling discarded readErr, losing cancellation/deadline identity. Preserve the wrapped read error.
- Four synthetic 200/503 × cancel/timeout tests pass on top of the shared body-cancellation change (PR #202); the 503 classification tests failed before this fix. Full pkg/pigo race 33.842s and vet passed. No idle-timeout semantics, automatic retries, live provider validation or deployment introduced.
## 2026-11-13 — OpenAI-compatible Gemini tool signatures

- Audited upstream earendil-works/pi #10157 against Google's documented OpenAI-compatible `tool_calls[].extra_content.google.thought_signature` contract. pi-go dropped the field on parse and replay.
- Preserve the opaque value in the existing ToolCall.ThoughtSignature slot, including late signature-only streaming deltas; replay only for identical provider/API/model identity. No fabricated signatures, cross-provider forwarding or gateway-specific metadata passthrough. Native Google part-signature PR #201 is independent.
- HTTP SSE and message-fallback regressions cover parallel signed/unsigned calls, Context JSON persistence, replay and cross-model/provider/API stripping. Both fail on original master and pass with the fix. Live-provider behavior was not tested and historical missing signatures cannot be recovered. Validation details are tracked in the PR.

## 2026-11-13: Search hints for already declared tools

- Audited pi #11921 body/comments. Reproduced direct-tool search incorrectly saying no allowed tools matched. When no inactive tools match, report matching tools already present in the current model context without reloading them or spending selection records. Inactive matches retain priority; hidden tools and direct tools absent from current context are not hinted.
- Red/green direct lookup, repeated loaded lookup, selection-budget preservation, no dispatch and final permission/directory retirement regressions pass. Full agent/toolset race 8.300s and vet pass Go 1.26.5. No real MCP service or model was used; no merge/deployment.

## 2026-11-13: Nested Error output diagnostics

- Audited pi #10650 body and five comments. Go had a related but different failure: text/console/return of allSettled with a rejected host Error aborted with unsupported_json, rather than TS empty objects. Added output-only native Error name/message conversion; no stack/cause/extra-property copy or getter/toJSON invocation. Arguments/store/image stay plain JSON; custom subclasses unsupported.
- Red/green output regressions, mixed success/failure, native Error, explicit JSON.stringify preservation, rejected accessor, no tool dispatch for Error arguments pass. Full codemode race 23.232s, codemodetool 12.349s, toolset 6.742s and vet pass; final additional targeted race 4.469s passes. No live model/MCP or deployment.
## 2026-11-13: reject cancelled queue hook output

- Compared upstream earendil-works/pi#9783 with the Go engine. Offline regressions reproduced initial steering callback cancellation still appending its returned message and calling the model successfully; follow-up callback cancellation also appended unaccepted text.
- Check the context immediately before and after host queue getters. Cancelled callback output is not accepted; host getter errors and successful delivery remain unchanged. Document that host getters retain ownership of queue acceptance/rollback: the engine cannot reverse side effects inside an arbitrary getter.
- Two regression scenarios failed before the patch and passed afterwards. Full agent race tests passed (7.350s), plus agent vet; additional before-call cancellation and successful/error getter tests added and validated. No live provider, persistent host queue transaction, merge, CI dispatch, or deployment claimed.
## 2026-11-13: narrowly classify DashScope token throttling

- Compared pi issue #10656 with Alibaba Cloud's official error-code page (updated 2026-11-12): HTTP 429 insufficient_quota / Throttling.AllocationQuota with the two documented TPS/TPM messages is throttling, while free allocation exhaustion and overdue bills are not.
- Only explicitly configured alibaba/dashscope/bailian chat-completions models receive this exception. Require 429, recognized structured code/type and exact documented wording; do not infer from model name or relax OpenAI quota behavior. Unknown providers retain existing classification. No global code-based retry override.
- Explicit overdue-bill, budget and unpurchased-service codes on those providers now terminate instead of retrying generic 429. Existing retry count/delay bounds and no-stream-output boundaries remain authoritative.
- Two HTTP throttle cases failed before the fix, then passed. Added OpenAI/free-quota/zero-retry/overdue HTTP negatives and narrow-classifier cases. No live provider calls, new provider catalog, merge or deployment.
- Source: https://www.alibabacloud.com/help/en/model-studio/error-code
## 2026-11-13 — OpenCode Go Kimi K2.7 request shape

- Compared upstream pi issue #10237 (including the reporter's November 6
  correction) with `ae4e17f`. The report confirms a request-shape discrepancy,
  not a reproducible reasoning-content leak.
- Kimi's official parameter reference says K2.7 Code has always-on thinking,
  an optional `thinking` control and no `reasoning_effort` support:
  https://platform.kimi.ai/docs/api/models-overview . OpenCode documents this
  model on its Chat Completions endpoint. The pi issue's gateway-specific
  captured requests provide the additional OpenCode context:
  https://github.com/earendil-works/pi/issues/10237 .
- Corrected only `opencode-go/kimi-k2.7-code`: use the existing thinking-object
  format, never emit reasoning_effort, and exclude unsupported off from the
  catalog. Empty/default reasoning omits the optional control rather than
  sending disabled. Kimi K3 and all other model definitions remain unchanged.
- Actual local HTTP fixtures cover default, medium and high requests plus
  reasoning_content parsing. All three fail against the old catalog and pass
  with the fix. Go 1.26.10: OpenCode tests, the full pkg/pigo race suite and
  pkg/pigo vet passed. No real provider call, CI dispatch, merge or deployment.
## 2026-11-13: Chat Completions gateway routing audit (upstream #9211)

- Inspected https://github.com/earendil-works/pi/issues/9211. Its upstream
  Anthropic/catalog failure is not reproduced as a catalog claim here; pi-go has
  a narrower confirmed defect: both existing Chat Completions compatibility
  routing options were unused by the request builder.
- Serialize explicit OpenRouter settings as `provider` with snake_case fields,
  and Vercel settings as `providerOptions.gateway`. Preserve explicit false
  constraints and omit unconfigured routing; no hostname inference or new
  provider catalog entries. Public configuration structs retain their existing
  JSON representation. Sampling parameters cannot replace these protocol fields.
- Contracts checked against the official routing documentation:
  https://openrouter.ai/docs/guides/routing/provider-selection and
  https://vercel.com/docs/ai-gateway/sdks-and-apis/openai-chat-completions/advanced.
  Vercel's `provider` shorthand is for sort, not only/order. Routing enforcement
  remains the gateway's responsibility; ordering is not a hard allowlist.
- Red before the fix: both routing wire regressions and both sampling-override
  checks failed. Green after: exact serialization, custom-proxy HTTP/SSE fixture,
  consecutive OpenRouter/Vercel/plain-request isolation, package race tests and
  vet (Go 1.26.10). No real gateway request, credential, billing, Anthropic routing
  extension, downstream application validation, merge or deployment.
## 2026-11-13 — Anthropic fallback boundary safety (Pi issue 9074)

- Compared current open issue https://github.com/earendil-works/pi/issues/9074 with master ae4e17f and official https://platform.claude.com/docs/en/build-with-claude/refusals-and-fallback (read 2026-11-13). The shared Anthropic SSE parser silently dropped fallback markers, allowing pre-handoff tool calls to finish as executable toolUse and signed content to lose its boundary.
- Added a narrow explicit parse failure for unsupported fallback blocks. No model retry, signature rewriting, new fallback API, or successful mixed-model transcript is introduced. Partial content remains error evidence and existing failed-response replay filtering excludes it.
- Three local HTTP fixtures (before output, after thinking, after client tool) failed on baseline and pass with guard; focused race 1.039s. Full package validation recorded in PR. No live provider/account calls, merge or deployment. Full fallback content/persistence/replay and per-attempt accounting remain unsupported.
## 2026-11-13 — Avoid intermediate string in durable JSON clones (Pi 9010)

- Compared https://github.com/earendil-works/pi/issues/9010 with ae4e17f: the exact TypeScript prompt pipeline is absent, but compaction uses cloneValidated, which marshaled bytes then copied them into a string for decoding. Decode directly from bytes instead. Deep cloning, JSON validation, UseNumber and isolation remain unchanged; no truncation or relaxed ownership.
- A 1 MiB local benchmark (5 iterations, 3 repeats) showed before 8.20–9.05 MB/op and after 7.15–7.99 MB/op; roughly one payload-sized allocation removed, not a latency guarantee. Benchmark validates output. Added nested mutation isolation, >2^53 json.Number and invalid NaN regression.
- Full agent/session race passed 16.356s and vet passed before the added focused regression; focused regression rerun also passed. Independent read-only review found no blocker. Full compaction allocation/lifetime and host summarizer RSS remain unverified; not a complete fix for all upstream memory complaints. No live provider calls, deployment or merge.
## 2026-11-13 — Scoped terminal HTTP status evidence (Pi 11071)

- Compared upstream https://github.com/earendil-works/pi/issues/11071 with ae4e17f. Existing transport observation exposes status, but terminal provider_failure diagnostics discard it. Added optional http_status only at the shared HTTPStreamClient non-2xx error boundary and ProviderHTTPStatusOf accessor; ProviderFailure fields, retry classification/budgets and error text remain unchanged.
- Underlying error chain is retained; interrupted non-2xx body keeps body_read classification. HTTP200 stream errors, local/transport errors, older records and uninstrumented adapters do not infer status. Reader accepts integer diagnostic representations across JSON persistence and rejects invalid values.
- Local HTTP fixture baseline without wiring fails status401; patched 401/503, broken-body, single-attempt and clone/Context JSON restoration regressions pass focused race1.034s. Full package validation and independent review recorded in PR. No live calls, CI dispatch, deployment or merge. Coverage is shared HTTPStreamClient consumers only, not universal SDK/native-adapter status parity.
## 2026-11-13 — Avoid payload copies in read-only compaction-cut validation (Pi 9010)

- On ae4e17f, ValidateCompactionCut deep-cloned full argument/metadata payloads before completeTurnStarts, which only reads roles and tool identifiers and maintains its own pairing maps; no caller callback runs. Use a new combined slice with copied message elements, without copying unrelated payloads. PrepareCompaction and Compact retain their cloneValidated durable-JSON validation, and host callback isolation is unchanged.
- Earlier audit concern that cloneMessages performed JSON validation was corrected by source inspection: cloneJSONValue only recursively copies common maps/slices. No validation was removed. Existing complete-turn/tool-pairing checks remain unchanged.
- 1MiB argument benchmark (10x,2 repeats): baseline about1.06MB/op,12allocs; new1208B/op,4allocs. Do not read timing as reliable speedup or payload throughput. Added valid/invalid-cut assertions that nested payload and caller spare backing capacity are unchanged. Fullsession race16.710s/vet pass; focused mutation plus non-durable-input gate race1.139s. Independent review recorded in PR.
- No live provider, CI dispatch, merge or deployment. This is a narrow second allocation improvement, not complete compaction/host RSS optimization.
## 2026-11-13 — Explicit optional authentication for custom Completions endpoints (Pi 9508)

- After source comparison with https://github.com/earendil-works/pi/issues/9508 and owner-directed continued development, add OpenAICompletionsCompat.AllowUnauthenticated (default false). Only an explicitly opted-in Completions model with an empty resolved key may proceed without a synthesized Authorization header. Existing matched auth-map/env/explicit credentials and trusted header overrides retain their normal behavior. This option is not credential suppression, URL authorization or a security boundary; use a distinct custom provider identity for a public endpoint when no stored credentials should apply.
- Missing key still fails before dispatch by default; whitespace-only configured key is rejected rather than emitted as an empty Bearer or downgraded to anonymous. Authorization resolver errors still stop before dispatch. Other protocols are unchanged, and no built-in provider is opted in.
- The no-auth HTTP case fails on baseline (zero requests/missing key) and passes after fix. Tests cover omitted/false/true option, absent header, explicit key, whitespace key, trusted custom header, independent clone and matching-vs-unrelated stored credentials. Full pkg/pigo race32.535s and vet; added stored-credential focused race1.108s. Independent review recorded in PR. No live upstream, CI dispatch, merge or deployment.


## 2026-11-13 — Google terminal HTTP diagnostic parity

- Follow up pi-mono #11071 on top of the terminal-status diagnostic change: attach the actual non-2xx response status at native Google SSE error return. No retry, auth, stream parsing or error-body cancellation policy changes.
- Local HTTP fixtures reproduce missing 403/503 status on the baseline and verify the additive diagnostic, one request, clone/Context JSON round-trip; an HTTP 200 stream error containing code 503 does not become an HTTP 503 diagnostic.
- Validation: focused and full pkg/pigo race tests plus vet; no live provider or deployment. This branch depends on PR #216. Preserve the independent PR #205 error-body read/cancellation change when integrating; this change does not replace it.


## 2026-11-13 — Native Anthropic and Responses HTTP diagnostics

- Follow up pi-mono #11071 on top of PR #216: preserve actual terminal HTTP status at native Anthropic and OpenAI Responses SDK error boundaries, without changing retry policy, error text or classification. Stream-internal HTTP 200 errors never synthesize HTTP status from provider error codes.
- Local HTTP fixtures reproduce missing 403/503 status on both baseline adapters and verify clone/Context JSON persistence and one request; a Responses 503→403 retry fixture records final 403 with exactly two requests.
- Validation: focused and full pkg/pigo race tests, vet and independent review. No live provider, merge or deployment. This does not claim universal SDK/hosted-adapter coverage.


## 2026-11-13 — Transfer owned summary request prefix

- Partial follow-up to pi-mono #9010: after durable JSON normalization and system-message filtering, Compact transfers its already detached prefix to the summarizer instead of copying all tool arguments once again. All existing durable validation and retained-tail cloning remain.
- Callback mutation regression covers raw arguments, originally shared caller metadata, retained tail, and a callback-held request mutated after Compact returns. Independent review found no ownership blocker; full session race and vet passed.
- A reproducible 64KiB/1MiB/4MiB pipeline benchmark measures Prepare and Compact separately. This removes one payload-sized allocation from Compact, not the remaining JSON/transcript copies, process RSS or provider latency. No live model, merge or deployment.


## 2026-11-13 — Codex WebSocket handshake HTTP diagnostic

- Partial #11071 follow-up: retain an actual failed WebSocket upgrade HTTP status without parsing error text, changing fallback/retry policy, or restarting an already-streaming response. Successful HTTP 200 with a failed upgrade remains a protocol error without non-2xx status.
- Local403/502 baseline failures verify status and Context JSON round-trip, one connection attempt, and preserved bad-handshake error identity; existing no-fallback-after-start regressions remain. Full pkg/pigo race, vet and independent review.
- Depends on PR216. Not a solution to #12124 service-enforced long-running connection limits; no live model, merge or deployment.


## 2026-11-14 — Integrate Pi issue PRs #200–222 for review

- Rebuilt the 23-PR stack from verified remote heads on master ae4e17f in a separate integration branch. Retained both sides of worklog additions; resolved Google cancellation/status and Anthropic cancellation/status code conflicts without losing cancellation identity or actual non-2xx status.
- Added cancel/deadline × HTTP200/503 classification/status regressions. Final focused race1.345s passed; isolated incorrect-resolution overlays both fail as expected. Independent static review found no blocking conflict-resolution issue.
- Go1.26.11 remote Linux: full29-package race passes (runtimeeval403.169s, provider33.471s); full vet; examples tests/vet; module verification and read-only graph pass. No live providers, paid model calls, CI dispatch, master merge, release, downstream update or deployment.
- Source heads, integration decisions, verification and remaining scope are in docs/pi-issue-integration-20261114.md. Existing PR branches are untouched. Ordinary git push lacked credentials; publish the exact tested snapshot through the GitHub connector if necessary.

## 2026-11-14 - Open PR review and consolidated repair

- Reviewed the initial 23 open PRs (#200-222), then the #223 integration snapshot
  created during this review. GitHub discussions contained no review comments.
  Each original PR's added/affected focused regressions passed on Windows.
- Fixed two reproduced defects in #201 and #207: agent persistence lost signed
  empty/absent-text parts, and declared-tool hints truncated descriptions before
  matching. Published both repairs and synchronized them into #223.
- Refreshed #205 from #202, and integrated cancellation dependencies into #219
  and #220 with tested conflict resolutions preserving HTTP status and cause.
  These individual branch updates were published without merging any PR.
- A separate local integration of all 23 candidates passed tests for pkg/pigo,
  agent, agent/session, mcp, codemode, agent/codemodetool and agent/toolset;
  root-module test compilation and vet passed. Shared worklog additions survived
  all integration conflicts. The #223 repair has identical production Go source;
  its focused agent/toolset/provider race tests and affected-package vet passed.
- Git HTTPS became unavailable after the earlier pushes. #220 and this #223
  repair use the GitHub connector, with tested-tree equality and expected-head
  checks protecting publication. Original workspace README edits remain intact.
  No full-repository runtime/race repeat, examples repeat, UI acceptance, live
  provider request, main-branch merge, release or deployment was performed here.

## 2026-11-14: post-merge Pi issue follow-up

Synced master `9a8e190` after #223; original #200–222 remain superseded. Rechecking Mistral #12148 found no Go strict-tool emission, but independently reproduced dropped cancellation/timeout errors while reading non-2xx bodies. Preserve the original read-error chain with a minimal adapter fix and targeted cancel/timeout × 200/503 regressions. MCP #11763 does not map to current go-sdk cancellation propagation (SDK cancellation race regression passed three times); Code Mode #11122 has no matching TS renderer. See `docs/pi-issue-followup-20261114.md` for scope and unresolved image-count budgeting. No live models, paid execution, merge, release or deployment.

## 2026-11-14: DeepSeek error-response cancellation boundary

From master `9a8e190`, independently of Mistral #224, reproduced loss of cancel/deadline classification while reading native DeepSeek non-2xx bodies; preserve readErr with `%w`. HTTP200 controls and matching CommandCode cases already pass, so CommandCode is unchanged. Added regression for read-error identity, one request, body closure and non-cancellation error behavior. See `docs/pi-deepseek-error-body-20261114.md`; no extra retry/timeout policy, live model, release, merge or deployment.

## 2026-11-14: upstream contract regression guards

Rechecked pi #11226 and #9134 on master `9a8e190`: Go already avoids the top-level Code Mode binding collision and preserves root Anthropic tool-schema constraints. Add real sandbox/serialized request regressions rather than unnecessary runtime patches. Temporary overlays recreating each reported defect make the new tests fail as expected. Notes distinguish these negative findings from the independent Mistral #224 and DeepSeek #225 fixes. See `docs/pi-upstream-contract-guards-20261114.md`; no real service, paid model, merge or deployment.

The same follow-up documents exectools host-owned `ExecutionModeSequential` for dependent command/read batches after an offline ordering reproduction; no global scheduling default changed.

## 2026-11-14 — Optional image budget after #223

- Baseline master 9a8e190; rechecked open #224–226 to avoid overlap. Pi issue #10162 reports long-running screenshot history exceeding one gateway's limit. Offline baseline diagnostic confirmed TransformMessages keeps 31 images; this is not a universal 30-image rule.
- Added opt-in pigo.ApplyImageBudget with host MaxImages and explicit PruneBefore boundary. Defaults unchanged; preserves all user/assistant images and protected suffix, omits only oldest eligible tool images with markers, retains tool associations and metadata. Protected overflow fails atomically. Canonical representation checks prevent undercounting; copy-on-write avoids modifying history. Host integration is deliberately not automatic.
- Independent review found pointer/nil/clone pitfalls in the initial draft; corrected with explicit enabled-policy validation and copy-on-write. Final read-only review found no blocker. Full pkg/pigo race passed 34.058s and vet passed; final added COW assertion and all image-budget tests passed three times with race (1.050s), final vet passed. Go 1.26.11, offline only. No full-root test, real provider, automatic CI, merge, release or deployment. See optional-image-budget.md for integration limits.

## 2026-11-14 - Review and merge open PRs #224-227

- Reviewed all four open drafts and their actual provider/sandbox paths. No existing
  review threads or CI checks were present; repository CI remains manual-only.
  Mistral and DeepSeek retain cancellation/deadline causes without new retries;
  the image budget stays explicit and opt-in, protecting caller-selected evidence.
- Corrected #226 documentation: agent/codemodetool propagates Native sequential
  tool policy to sandbox RunOptions.Sequential, including Promise.all host calls;
  standalone sandbox hosts must configure it themselves. Runtime code is unchanged.
- Windows Go 1.26.4, offline fixtures: focused Mistral/DeepSeek/CommandCode,
  image-budget, Anthropic-schema and real-sandbox lexical tests pass. Integrated
  full pkg/pigo race passed (37.906s), codemode race passed (24.310s); affected-package
  vet and diff checks pass. No full-root/examples repeat, live provider, UI
  acceptance, CI dispatch, release, downstream update or deployment.
- Preserved every append-only worklog addition while updating the PR branches.
  #224-226 are merged; #227 is the final reviewed candidate for the authorized
  merge. Git HTTPS failed, so GitHub API delivery checks exact local/remote tree
  equality and expected branch heads before publication and merge.
- Reused the clean review worktree. The original workspace's uncommitted
  superagent/README.md edit remains untouched.

## 2026-11-14 - Publish v0.23.1 patch release

- User requested a small release after merging #224-227. Confirmed v0.23.0 is
  the latest remote tag and v0.23.1 is unused; release notes also cover #198-199
  and the reviewed #223 integration since the previous version.
- Updated only pkg/pigo.Version, the examples module requirement and release
  documentation. Preserved the original workspace's uncommitted README edit.
- Read-only root/examples module graphs passed with GOWORK=off and GOPROXY=off;
  version references, formatting and diff hygiene checked. Reused preceding
  review evidence; no release-time full tests, race rerun, binary compilation,
  packaging, live service, CI dispatch, deployment or downstream update.
- Publication uses an expected-head update of master, an annotated v0.23.1 tag
  and a GitHub Release with no uploaded assets. Exact tree and tag-target checks
  protect API publication while Git HTTPS is unavailable.

## 2026-11-14 - Explicit HTTP request body preflight

- Evaluated upstream pi #12105 on master 755e003: 400/413 is terminal for the offline Codex fixture, but reusing a caller's oversized context sends the same byte volume. The image-count helper deliberately does not solve byte caps.
- Added opt-in `NewHTTPRequestBodyLimitTransport`: an explicit positive HTTP body limit, fail-closed unknown length, bounded actual-byte validation, context cancellation, original-body close-once, and replayable cloned request. Fixed typed error text excludes request contents. No automatic installation, trimming, cap inference, retry or WebSocket coverage.
- Independent review led to handshake-based blocked-read cancellation, actual preflight-attempt count, limit+1/no-read, original GetBody and trailer preservation tests. Final full pkg/pigo race passed (39.521s), vet passed, targeted race x3 passed before final test additions; Go1.26.11. Local HTTP fixtures only, no live model, production or CI dispatch.
- Additional closed-issue audit: #9986 cancellation preserves paired results in four execution modes; #12131 model switch preserves original images without stale warning; #12019 explicit reasoning effort works, but independent reasoning-token metrics remain a broader design gap. #12066 basename-only find and #12118 synchronous bounded read have no reported TypeScript/Node root cause. No speculative runtime changes for those issues.

## 2026-11-14 - Preserve provider-native finish diagnostics

- Reproduced upstream Pi #11931 on master 755e003: OpenRouter-style native_finish_reason was discarded from error diagnostics. Preserve a distinct nonempty native reason, quoted, only when the existing finish reason is classified as error. Normal stop and error classification remain unchanged; no retry permission is added.
- Baseline regression failed; targeted Completions race repeated three times passed (1.522s), full pkg/pigo race passed (38.911s), vet passed, and independent review passed. Empty/same-value native reasons and normal stop are covered. Go terminates immediately on the first error finish, so trailing usage does not overwrite this diagnostic.
- Diagnostic strings remain untrusted provider data. No live provider, release, deployment or downstream dependency update.

## 2026-11-14 - Recognize explicit input-token limit overflow

- Upstream Pi #11675's `Input too long: model limit N tokens` wording was not recognized on master 755e003. Added a narrow pattern requiring a numeric model token limit, including comma-formatted counts, without changing token estimation, output clamping or retry/compaction behavior.
- Baseline plain/comma fixtures fail; positive and negative tests retain error-only classification and rate-limit exclusions. Added the example to existing Chat/Responses HTTP wire regression coverage so classification does not replay requests. Full pkg/pigo race passed (39.874s), vet passed, and independent review checked the scope. No live-provider validation or deployment.

## 2026-11-14 - MCP SSE CR-only line endings

- Reproduced upstream pi #11764 against 755e003: LF/CRLF RPC observation passed while CR-only lost the response. Both the observer and pinned Go MCP SDK consumed LF-only framing.
- HTTP SSE now recognizes CR immediately and emits CRLF for the pinned SDK, swallowing a following LF across chunks. Existing LF/CRLF framing and JSON payload bytes are preserved; stdio is unchanged. Frame limits conservatively count normalized bytes, including the added LF for CR-only lines. This is delimiter normalization, not a byte-for-byte SSE framing promise. EOF handling retains existing observer/SDK semantics; no new incomplete-event dispatch behavior is introduced.
- Added one-byte fragmented/mixed endings, comments/empty lines, trailing CR/EOF, escaped JSON byte preservation, normalized whole-event limits, open-stream prompt delivery, close-unblocking and actual SDK tool-call tests. A bounded microbenchmark records linear buffered line reading, not production performance claims.
- Go 1.26.10: targeted race tests repeated three times passed; final full `go test -race ./mcp -count=1` passed (8.641s) and `go vet ./mcp` passed. Independent final full MCP race (7.248s) and vet also passed. Offline local fixtures only; no external server, live OAuth/model, production deployment or CI dispatch.

## 2026-11-14 - Scoped Codex session resource cleanup

- Compared upstream pi #11676 against master 755e003. A local WebSocket fixture reproduced a narrower Go defect: explicit `CleanupSessionResources(sessionID)` returned success while retaining the built-in Codex connection. No SuperAgent/Harness ownership policy is imported.
- Registered Codex's session-scoped cleanup, removing matching cache entries and timers and closing sockets without clearing unrelated sessions. Empty/unknown IDs are not global cleanup; repeated cleanup is safe and later requests can reopen the session. Hosts must quiesce new requests first.
- Verified two-session isolation/reuse/reconnect, concurrent cleanup/release without cache resurrection, existing timeout/TTL behavior, and the red baseline. Targeted race x3 passed; full `go test -race ./pkg/pigo` passed in 42.834s, `go vet ./pkg/pigo` and `git diff --check` passed. No live provider, paid calls, deployment or manual CI dispatch.

## 2026-11-14 - Explicit Responses additional-tools compatibility switch

- Audited upstream Pi #11637: a custom gateway can inherit a native model's additional_tools behavior. Added optional OpenAIResponsesCompat.SupportsAdditionalTools=false to send the complete current tool set at top level instead. Nil retains defaults; true does not grant registry capabilities. No URL guessing, automatic fallback, system-message capability change, or previous_response_id relaxation.
- Deep-copy the new pointer and cover late additions/removals, redeclarations, historical calls/results, current-tool uniqueness, unknown-model true and dynamic full-history guards. Added gateway configuration documentation. Independent review passed. Full pkg/pigo race passed (41.935s), vet passed; subsequently expanded replay/redeclaration test plus new switch/clone tests passed race count3 (1.236s). No runtime changes followed full-suite validation.
- Broad repeated legacy tests hit an existing duplicate-provider-registration panic; the complete suite was run once, not claimed repeat-safe. No live-provider or deployment validation.

## 2026-11-14 - Z.AI periodic quota retry boundary

- Reproduced upstream pi #11537 against 755e003 using a local HTTP fixture: Chat Completions retried Chinese HTTP 429 code 1308 three times with MaxRetries=2; the Go Anthropic transport already made one request. Official https://docs.bigmodel.cn/cn/api/api-code and https://docs.z.ai/api-reference/api-code identify 1308 as a periodic usage cap, distinct from transient 1302/1305 throttling.
- Stop Chat Completions retries only for explicitly identified zai/zhipu/bigmodel providers, HTTP 429 and structured code 1308. Accept string/numeric codes and nested or top-level payloads, with nested error authoritative. Do not infer routing or policy from model names/URLs, apply a global Chinese-message heuristic, change other business codes, or add an agent retry loop. Anthropic behavior remains unchanged.
- Offline regression verifies one physical request, error stop reason, original reset timestamp and HTTP 429 diagnostic. Negative coverage retains existing retry behavior for unrelated providers, model-name-only matches, wrong status, 1302/1305, unstructured prose, malformed JSON and conflicting outer/nested codes.
- Go 1.26.10: targeted quota/DashScope regression tests with race repeated three times passed (1.600s), full `go test -race ./pkg/pigo -count=1` passed (40.655s), and `go vet ./pkg/pigo` passed. Initial test-link attempt ran out of shared temporary disk space; builds were moved to workspace and rerun successfully. No live credentials, paid model calls, production deployment or CI dispatch.

## 2026-11-14 - Opt-in scoped Google tool-result image encoding

- Confirmed two adjacent Google tool results encode images as sibling parts on v0.23.1, without structural per-function ownership. Verified Google's GenerateContent FunctionResponse.parts contract and Gemini3+ support boundary in official API/Cloud docs (accessed2026-11-14; publication date unavailable).
- Add GoogleGenerativeAICompat.SupportsMultimodalFunctionResponses=true for explicit verified model/endpoint support: nest each result's images under its own functionResponse, preserving IDs, names, output/error and image order. Nil/false retain legacy wire; no model catalog or AI-relay admission changes, and default legacy ownership is not claimed fixed. New pointer is deep-copied.
- Offline baseline wire regression fails; opt-in paired-image, multi-image, error/text and immutability tests pass. Final runtime full pkg/pigo race passed39.295s and vet passed; independent static review passed. Subsequent test-only additions check nil Compat and MIME preservation, and the final targeted tests passed race count3 in1.063s. No actual Google model calls or deployment. See docs/google-multimodal-function-responses.md for support/legacy limits.

## 2026-11-14 — OpenCode Go documented protocol endpoints

- Followed upstream [pi #11132](https://github.com/earendil-works/pi/issues/11132) and [official Go endpoints](https://opencode.ai/docs/console/go/) (accessed 2026-11-14). Update only built-in OpenCode Go defaults to `inference/go/openai/v1` for Chat/Responses and `inference/go/anthropic` for Messages. Caller-provided BaseURL and model/protocol choices are unchanged. No new models or account settings.
- Literal catalog regression failed on base755e003 and passes after the two-constant change. Local HTTP fixtures assert final protocol paths across Complete/CompleteSimple and preserve session-header override tests. Targeted race x3 passed1.449s; full pkg/pigo race passed38.571s; vet passed. Independent review found no blockers.
- No real provider requests, credentials, paid inference, deployment, or claim that old endpoints have stopped working. This aligns defaults with documented routes, not a live service acceptance result.

## 2026-11-14 - Bounded CLI credential-file reads

- Upstream pi #11421 concerns project settings; the related Go issue is `loadAuth` reading current-directory `.pigo/auth.json` with unbounded `os.ReadFile`. A synthetic FIFO blocked a bounded child process, and a final symlink to synthetic credentials was followed before the fix. No real credentials or device stream was read.
- Restrict this CLI read to regular files up to 1 MiB, using a bounded reader to handle growth after Stat. Unix uses actual-open NOFOLLOW/NONBLOCK plus descriptor validation; Windows opens the final reparse point and rejects reparse/non-disk handles. Other platforms fail closed. Preserve empty-map failure behavior without logging contents. Do not change saveAuth, library credentials or home-auth integrations.
- This protects the final component, not parent-directory symlinks, atomic snapshots of concurrent writes, or deadlines for arbitrary filesystem I/O. Separate write-path hardening is not included. Documentation had no explicit host symlink contract for this default CLI store.
- Linux Go 1.26.10: new/roundtrip targeted race tests repeated three times passed (1.441s), full internal/cli race passed (1.205s), and vet passed. Windows amd64 test binary cross-compilation passed, not runtime validation. Other Unix targets were not executed. An initial child-process race test hit the race runtime's exit sleep; the fixture now disables only that sleep and requires successful child exit.
- Added valid/exact-limit/oversize/directory checks plus Linux FIFO/final-symlink regressions. No deployment, external auth, paid calls or manual CI dispatch.

## 2026-11-14 — Responses foreign tool-call replay IDs

- Reproduced [pi #10106](https://github.com/earendil-works/pi/issues/10106) on base755e003: two completed foreign calls with the same ID produce duplicate function-call/output IDs in final Responses JSON. The ordinary Responses builder now deterministically renames later complete foreign pairs, reserving all original call/result IDs and preserving output association and original history.
- Scope is intentionally narrow: no native/mixed Responses collision repair, no Codex builder change, no deduplication. Same-round ambiguity or missing/duplicate/mismatched results returns a builder error; repair-needed histories with previous_response_id are rejected rather than guessing server-side references. See docs/responses-foreign-tool-ids.md.
- Baseline regression failed, fixed regression passed. Final runtime full pkg/pigo race passed44.884s and vet passed; independent targeted race x3 passed1.214s. Extra parallel out-of-order result test was added after full run and separately exercised in final targeted race x3 (1.313s). Offline serialization/localhost only; no real model calls or service acceptance claim.

## 2026-11-14 — Reject empty Anthropic tool-use terminal responses

- Reproduced [pi #9681](https://github.com/earendil-works/pi/issues/9681): a complete message_start/message_delta(tool_use)/message_stop stream with no tool call was accepted as successful toolUse, silently ending a turn. The terminal non-hosted Anthropic parser path now reports a typed parse failure (`missing_tool_call`) instead of done.
- Usage remains available (fixture output168); no automatic retry was added (one HTTP request with MaxRetries2). Thinking/text-only cases fail; normal empty end-turn, actual tool calls, and hosted/deferred paths remain unchanged. This does not add argument validation or attempt to repair partial tools.
- Baseline regression failed; focused Anthropic/Kimi race suite passed5.051s; new boundary tests race x3 passed1.068s; final runtime full pkg/pigo race passed47.423s and vet passed. After test-only failure-kind/reason assertions, final targeted race x3 passed1.098s. Independent review found no blockers. Offline localhost fixtures only, no live provider acceptance or deployment.

## 2026-11-14 - Distinct Responses text message item IDs

- Audited upstream Pi #5165 and reproduced a separate shared Responses/Codex converter defect: multiple text blocks in one assistant message received the same synthetic message item ID. Preserve the first text ID and give subsequent text blocks deterministic message/block-index IDs, without merging or reordering text, thinking, or tool items. Single-text wire behavior and the existing text-signature handling remain unchanged. This does not rewrite opaque provider IDs or solve arbitrary caller-supplied cross-type collisions.
- Baseline regression failed; both request builders now pass serialized-wire tests covering skipped empty text, native text signatures, interleaved reasoning/tools, multiple messages, and source immutability. Targeted race tests passed three times (1.190s); full pkg/pigo race passed (39.574s) and vet passed; independent static review passed. No live model calls or deployment.

## 2026-11-14 — Chat Length with incomplete tool identity

- Follow-up to #5921/PR242: localhost Chat → Pigo adapter → Engine probes confirmed that a Length response with blank tool name/ID still emitted invalid identity on the next request. Blank ID also caused the adapter to drop the empty-ID tool result and message transformation to synthesize another empty-ID result. No live provider rejection was claimed.
- Narrow the earlier Length exclusion intentionally: a terminal Length batch with missing/whitespace ID or name now uses the existing typed malformed_tool_call failure path before toolcall-end/done. Remove the entire malformed batch to avoid orphan sibling results, retain text/thinking/usage and earlier partial evidence. Identity-complete Length, including truncated arguments, keeps its original Length/error-feedback/recovery behavior. Unrelated errors/abort, other providers, custom model output and old saved history are not repaired.
- Expanded provider regressions across stop/tool_calls/length and blank/missing identity; ordinary/gated actual HTTP integration covers malformed mixed batches, no execution/results/automatic second request, Continue rejection and safe explicit-prompt recovery. A separate complete-identity Length fixture verifies normal error feedback and automatic recovery without executing tools or gates. Overlaying the pre-follow-up runtime reproduces the new failures.
- Final runtime full pkg/pigo race passed (42.143s); full agent race passed again after the normal gated-Length fixture (7.148s). Both packages passed vet. No live calls, deployment or changes to retry policy.

## 2026-11-14 - Reject completed Chat tool batches with missing identity

- Audited upstream Pi #5921 and reproduced Chat returning a successful tool-use response with blank tool name/ID. At successful stop/tool-use finalization only, reject blank identity with a typed malformed_tool_call parse error and remove the entire executable tool batch from the final response using a fresh content slice. Preserve text, reasoning metadata and usage; finalize indexed reasoning before filtering. Earlier streamed partial evidence is not authorization to execute tools. No automatic retry or toolcall-end/done for the malformed batch.
- Late identity deltas and nonempty unknown tool names remain supported; length truncation and unrelated errors retain their existing behavior. This is not a repair of arbitrary custom Model responses, other provider protocols, or already-poisoned saved history.
- Baseline provider and actual agent regressions reproduced the defect. Fixed localhost provider tests cover blank ID/name, mixed valid/invalid siblings, late identity, unknown names, indexed reasoning and length boundaries. Real PigoStreamModel ordinary/gated tests verify no tool execution, no tool results, no second automatic HTTP request; direct Continue retains its existing assistant-tail rejection, while an explicit new prompt resumes without orphan tool traffic. Independent static review corrected two initial boundary issues before final validation. Final provider targeted race passed three times (1.511s); full pkg/pigo race (40.453s), agent race (8.051s), and vet of both packages passed. The final test-only Continue assertion strengthening passed independent targeted race three times (1.076s). No live model calls or deployment.

## 2026-11-14 — Preserve late terminal reasoning ciphertext

- Reproduced [pi #4272](https://github.com/earendil-works/pi/issues/4272): an already completed reasoning item without encrypted content caused final response output carrying the same item's ciphertext to be skipped. Shared Responses/Codex parsing now fills only absent, null or empty encrypted content for one exact nonempty reasoning ID. Existing ciphertext and unrelated text/tool terminal behavior remain unchanged; no new output blocks or repeated lifecycle events.
- Signature updates preserve unknown JSON fields and large integer values via RawMessage. A new content slice preserves already emitted partial snapshots. Ambiguous IDs, missing IDs/ciphertext, malformed signatures and invalid existing ciphertext types are left unchanged. This does not introduce Azure deployment support or change store options.
- Protocol sources: [OpenAI reasoning guide](https://developers.openai.com/api/docs/guides/reasoning) and [Azure Responses guide](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/responses?tabs=rest). Stateless multi-turn use needs replayable encrypted output. Localhost SSE and serialized next-request fixtures cover ordinary Responses and Codex; no live Azure/OpenAI request or paid validation.
- Baseline regression failed. Final slice-identity/terminal-only targeted race x3 passed1.447s; added null/wrong-type boundaries targeted race x3 passed1.196s. Full pkg/pigo race passed42.342s; vet passed. Independent reviews found no blocking issue. Old stored signatures missing ciphertext cannot be retroactively repaired without the original terminal response.

## 2026-11-14 - PR #243 review correction: ambiguous terminal reasoning

- Reproduced duplicate reasoning IDs in a terminal Responses output selecting the
  first opaque ciphertext for an already completed item. Require a unique
  reasoning ID in the terminal output before filling the missing signature.
- The new localhost HTTP regression failed for both Responses and Codex before
  the fix. All terminal ciphertext tests pass with race on Windows Go 1.26.4.
  Existing signatures, completed content and event counts remain unchanged.
- Offline fixtures only; no live model, CI dispatch, release or deployment.

## 2026-11-14 — xAI Chat independent reasoning usage (#5771)

- Reviewed [sub2api #5771](https://github.com/Wei-Shaw/sub2api/issues/5771) and the official [xAI Chat reference](https://docs.x.ai/developers/rest-api-reference/inference/chat-completions) (page updated 2026-10-20). Its sample reports prompt32, completion9, reasoning94 and total135. The [usage pricing reference](https://docs.x.ai/developers/advanced-api-usage/prompt-caching/usage-and-pricing) (updated2026-05-10) prices reasoning as completion output. Baseline755e003 reproduced loss: Input26/CacheRead6/Output9/Total41.
- Only explicitly configured `Provider:"xai", API:"openai-completions"` now reconciles separately reported reasoning when prompt/completion/total are present, nonnegative, the existing input/cache split matches prompt, and the total remainder exactly equals reasoning. Staged subtraction prevents correction-induced integer overflow. Missing/null/inconsistent counts, already-inclusive output and all other providers/APIs preserve prior behavior. The internal usage parser tracks three field presences without changing existing integer consumers.
- No native xAI provider/catalog was added. Existing Command Code `xai/grok-*` models use Responses and are unaffected. This does not infer provider identity from model names or URLs, invent missing usage, change prices, or introduce generic gap-filling.
- Offline coverage includes the official example, provider/API boundaries, missing/null/zero fields, inconsistent totals/cache overrides, integer boundaries, and localhost SSE repeated-usage/cost accounting. No paid/live requests or production deployment. Targeted race×3 passed in 1.651s; independent review/probe race×3 passed in 1.377s; final full `pkg/pigo` race passed in 39.643s and `go vet ./pkg/pigo` passed.

## 2026-11-14: Google per-request continuation finish reason

- Audit source: upstream earendil-works/pi #12097. Google's official
  js-genai src/types.ts documents CONTINUATION as reaching a per-request token
  limit before generation is complete, with a candidate continuation token
  usable in a subsequent request. Official js-genai v2.29.0 (2026-10-13)
  already records automatic-continuation handling; this is not a claim that
  the enum was first introduced in that release.
  Sources: https://github.com/googleapis/js-genai/blob/main/src/types.ts and
  https://github.com/googleapis/js-genai/releases/tag/v2.29.0 .
- Map this explicit finish reason to the existing MAX_TOKENS/length boundary
  in the native Google provider instead of treating it as an unknown error.
  Preserve partial text, tool calls and usage. STOP and unknown/error reasons
  retain their existing behavior. No token consumption, automatic continuation,
  additional network request, retry-policy change, or Vertex support is added.
- Baseline localhost regression failed before the mapping. Real SSE fixtures
  cover STOP/MAX_TOKENS/CONTINUATION with and without a tool call, preserved
  usage and exactly one HTTP request even with retries configured. Unknown
  and safety/malformed finish reasons remain errors.
- Final runtime passed full pkg/pigo race tests (40.050s) and go vet.
  Independent read-only review found no blocking issue. No real provider,
  production or paid-model validation was performed.
- Final test-only tool-ID assertion: continuation targeted race tests repeated
  three times passed (1.152s).

## 2026-11-14: Anthropic provider-reported model diagnostic

- Root-directed relay probe audit: Anthropic message_start.message.model was
  discarded, so callers could not distinguish a requested alias from the model
  identifier reported by the upstream. A localhost streamed-response regression
  failed before this change. The official stream shape is documented at
  https://platform.claude.com/docs/en/build-with-claude/streaming .
- Parse the model field and retain a nonempty value different from the requested
  model in the existing ResponseModel diagnostic, matching the Chat convention.
  Missing, empty, or same-model values do not overwrite a previously retained
  diagnostic; with no differing value the diagnostic remains empty, allowing
  callers to use their existing requested-model fallback without claiming an
  observed model. Requested Model, Provider and API stay unchanged.
- This is provider-reported metadata, not proof of the actual executing model.
  It does not change routing, pricing, signature replay identity, model catalog,
  fallback behavior, or relay deployment. The shared Anthropic/Kimi parser keeps
  the same rule; no new provider-level inference is introduced.
- Real localhost SSE fixtures flush separate events and cover different, same,
  empty and missing model fields, response ID, partial-event diagnostics, text
  and usage. A direct shared-parser fixture checks later empty/missing/same
  echoes do not clear a retained diagnostic or mutate Kimi request identity.
- Final runtime full pkg/pigo race suite passed (39.994s), followed by go vet.
  Final test-only identity/text assertions passed targeted race tests three
  times (1.102s). Independent static review and targeted race tests three times
  passed (1.112s). No real provider or production validation was performed.

## 2026-11-14: Recognize explicit LiteLLM context-overflow diagnostics

- Upstream pi #11492 reports LiteLLM's ContextWindowExceededError and
  "Context Window exceeded for given call" diagnostic. LiteLLM's official
  exception mapping documents the former as an HTTP 400 context-window error:
  https://docs.litellm.ai/docs/exception_mapping . Local regressions confirmed
  these explicit forms were not recognized by the existing classifier.
- Add word-bounded, case-insensitive recognition of the class name and exact
  diagnostic phrase. Keep the explicit StopReasonError prerequisite and the
  existing rate-limit exclusions. Do not add a generic numeric token-count
  heuristic, change request limits, compact history, or retry requests.
- Regression cases include the reported forms, uppercase spelling, non-error
  responses, rate-limit exclusions, embedded lookalike names, unrelated window
  configuration, and a token-count-only message. This standalone change does
  not include the separate earlier input-model token-limit patch.
- Final standalone base755e003 verification: targeted overflow/token-limit race
  tests repeated three times passed (1.832s), full pkg/pigo race suite passed
  (40.857s), and go vet passed. The standalone tree has no dependency on the
  earlier input-model token-limit patch. The same two-pattern implementation
  and final test file passed independent static review on the preceding branch;
  no live LiteLLM/provider call or production validation was performed.

## 2026-11-14: Preserve cancellation during Responses authorization

- Upstream pi #9883 identifies canceled provider setup being reported as an
  ordinary failure. An offline registered-provider fixture confirmed the Go
  Responses authorization error path returned `error` for a wrapped canceled
  context, unlike the existing Chat, Codex and Anthropic adapters.
- Route that one error path through the existing `applyRequestError` helper.
  Cancellation and deadline errors remain aborted; ordinary errors remain
  errors and typed provider-failure metadata is retained. Requested model,
  provider and API are unchanged. No retry policy or authorization flow changes.
- Targeted cancellation/deadline/ordinary/typed-error regressions verify one
  authorization attempt, no provider HTTP requests, one terminal error event
  with matching classification, and retained diagnostic text. Target race x3
  passed (1.250s); independent final target race x3 passed (1.243s).
- Final full pkg/pigo race suite passed (39.694s), followed by go vet.
  No real OAuth credentials, live provider calls, CI or deployment were used.

## 2026-11-14: Responses provider-reported model diagnostics

- Root-directed follow-up to upstream pi #2021 and the Anthropic diagnostic
  omission: ordinary Responses and Codex shared parsing discarded the response
  envelope's model field. Local SSE regressions reproduced missing diagnostics
  for created and terminal envelopes. No silent-downgrade allegation or actual
  execution identity has been established by these offline fixtures.
- Capture nonempty provider-reported identifiers different from the requested
  model in the existing ResponseModel field. Handle response.created and the
  completed/done/incomplete/failed terminal paths. Empty, missing or same-model
  echoes preserve an earlier differing diagnostic, matching existing Chat and
  Anthropic conventions; without one the diagnostic remains empty.
- Do not change requested Model/Provider/API, request routing, signature replay
  identity, model catalog or cost calculation. This metadata is diagnostic only.
  Earlier emitted partial snapshots retain the value observed at their event.
- Real localhost SSE fixtures exercise ordinary Responses and Codex, created
  plus completed/incomplete/failed envelopes, same/different/missing/explicitly
  empty fields, terminal-only reporting and retained prior diagnostics. They
  verify partial snapshots, request model, usage and nonzero requested-model
  pricing. No real model, account or deployment was accessed.
- Final runtime full pkg/pigo race suite passed (39.599s) and go vet passed.
  Independent static review and targeted race tests repeated three times passed
  (1.409s). Final test-only request/pricing assertions and response.done alias
  coverage passed targeted race tests three times (1.496s).

## 2026-11-14: Handle CR-only provider SSE line endings

- While checking upstream pi #9036, confirmed a narrower Go defect: provider
  SSE accepted LF/CRLF but treated CR-only events as one payload. This does not
  reproduce the report's unbounded JavaScript CRLF buffer or prove a real Codex
  backend uses these endings. Existing Go event/line limits already bounded it.
- Add a stateful Scanner split function accepting LF, CRLF and CR per the SSE
  line grammar (https://html.spec.whatwg.org/dev/server-sent-events.html).
  CR completes immediately; a subsequent LF is swallowed even across reads.
  Preserve the existing EOF flush, reader-error handling and payload/event
  budgets. Do not normalize JSON strings, change retries, or touch MCP PR232.
- Tests cover buffered/bytewise and mixed endings, trailing CR/CRLF/LF/no
  delimiter, escaped JSON CR and exact large integer bytes, multiline events,
  comments/empty lines, open-pipe immediate CR delivery, reader failure, and
  line/cumulative event limits. Local HTTP Chat/Responses/Google completion and
  Responses cancellation fixtures exercise the actual provider path.
- Final target race x3 passed (1.492s); independent target race x3 passed
  (1.392s). Full pkg/pigo runtime race passed (40.429s), followed by go vet;
  mixed-ending test-only additions subsequently passed the target suite.
  No live provider requests, CI or production deployment were performed.

## 2026-11-14 — Preserve Anthropic initial text/thinking blocks

- During the upstream #8430 framing audit, separately reproduced silent loss of
  nonempty content_block_start text/thinking/signature in the shared Anthropic
  and Kimi parser. The official Anthropic Go SDK accumulator preserves the
  initial block then appends deltas; its tests include nonempty initial text and
  thinking: https://github.com/anthropics/anthropic-sdk-go/blob/main/messageutil.go
  and https://github.com/anthropics/anthropic-sdk-go/blob/main/message_test.go .
- Initialize existing content values from those three fields. Do not synthesize
  delta events, change tool-input handling, reorder blocks, or alter terminal
  policy. A signature prefix and later signature deltas concatenate once.
- Real localhost SSE regression: both providers, initial-only and initial-plus-
  delta cases failed on master755e003; empty-initial controls remained valid.
  Tests cover interleaving, UTF-8, initial partial snapshots, start/end counts,
  no additional deltas, usage and requested identity.
- Target race x3 passed1.102s; final full pkg/pigo race passed39.897s and vet
  passed. Independent review found no blocker; independent target race x3
  passed1.115s. No live provider, signature validation, CI, deployment or release
  was performed.

## 2026-11-14 — Anthropic cache diagnostics observations (upstream #11866)

- Preserve bounded `message_start.message.diagnostics` in the existing assistant diagnostic list (`anthropic_cache_diagnostics`, `Details.diagnostics`). Missing, explicit null, pending `cache_miss_reason: null`, and a returned reason remain distinguishable. Null is not evidence of a cache hit; unavailable/not-found reasons are not evidence of a changed prompt.
- Retain only a bounded reason type and an optional non-negative integer `cache_missed_input_tokens`, using `json.Number` to preserve integers above 2^53. Unknown reason names are not interpreted; unknown payload fields are discarded. Malformed/oversized observations are ignored without failing the model response. Repeated message starts replace this observation without mutating prior snapshots.
- No automatic diagnostics opt-in, previous-message chaining, routing, billing, usage, or cache-policy changes. The diagnostic token estimate is never added to chargeable usage. This covers the shared Anthropic-compatible event parser; no live-provider acceptance or actual cache comparison was tested.
- Official protocol checked 2026-11-14: https://platform.claude.com/docs/en/build-with-claude/cache-diagnostics (no publication date established). Its streaming response location and three-state semantics inform this diagnostic-only projection.
- Local actual-SSE baseline failed because the diagnostic was absent; the fixture retains unchanged usage and exact large integers. Additional tests cover null/pending/unknown reason, payload filtering, malformed/oversized input, and repeated-start snapshot isolation.
- The retained raw diagnostic is capped at 4 KiB and the reason type at 128 bytes; this is not whole-payload preservation. Context JSON decoding uses `json.Number` only for this new diagnostic type, preserving large counters across save/reload while keeping legacy/unknown diagnostic numeric decoding unchanged. Null, empty, and missing Details remain compatible.
- Validation on final runtime: targeted diagnostics/context tests `-race -count=3` passed (1.642s); full `go test -race ./pkg/pigo -count=1` passed (39.557s) and `go vet ./pkg/pigo` passed. Independent final static review found no blocking issue. All requests were localhost fixtures; no paid/live call, CI dispatch, or deployment.

## 2026-11-14 — Streamed Chat reasoning signatures (pi #9534, OpenRouter #583)

- Accept `reasoning.text` streaming deltas with a nonempty string signature and absent/null text, normalizing the missing incremental text to empty before existing field validation. Persisted reasoning-detail validation is not loosened.
- A nonempty signature closes its text block. Later text starts another detail, even if both blocks report index zero. Explicit conflicting IDs/formats also prevent attachment to the prior text. This preserves the text/signature pairing rather than concatenating two signed thoughts and dropping the later signature.
- Evidence: official OpenRouter provider fix https://github.com/OpenRouterTeam/ai-sdk-provider/pull/583 and reasoning replay guidance https://openrouter.ai/docs/guides/best-practices/reasoning-tokens checked 2026-11-14. This supports complete signature-only deltas, not concatenation of fragmented cryptographic signatures; no speculative signature repair, provider retry, or model identity change is introduced.
- Baseline actual localhost SSE tests lost the one-block signature and incorrectly merged two blocks. New tests cover same-index signed blocks, outgoing replay, identity/format conflicts, invalid delta fields, null text, and unchanged strict persisted parsing. The old consecutive-detail test expected a second signed block to be discarded; it now requires a separate block while retaining opaque-large-integer and event snapshot assertions.
- Existing metadata policy remains: first-block unknown fields are retained; late merged chunks only fill the existing allowlist (id/format/index/signature). This is not full arbitrary late-field preservation. Empty assistant filtering is unchanged; replay fixtures include a normal answer. No real model call or quality claim.
- Final validation: targeted reasoning tests `-race -count=3` passed (1.366s); full `go test -race ./pkg/pigo -count=1` passed (41.748s), and `go vet ./pkg/pigo` passed. Independent final review and targeted race×3 passed (1.335s). No CI dispatch or deployment.

## 2026-11-14 - Exact integer schema validation at agent tool boundaries

- Audited Pi #11697 at the actual agent tool path, separately from the lightweight `pkg/pigo` validator. A local `$ref` to integer rejected raw JSON `2` because `json.Number` reaches jsonschema-go v0.4.3's string type classifier. No-ID/absolute-ID fixtures reproduce this; relative root `$id` base resolution is a separate unchanged restriction. The official upstream latest release remains v0.4.3.
- Project exact int64/uint64-range integers only for default schema validation, including decimal/exponent integer notation. Preserve executor arguments/history, leave numeric strings uncoerced through references, and retain existing default behavior outside this limited range. Use bounded decimal manipulation, not floating point or unbounded exponent expansion.
- The shared custom-parser/child-output validation projection now also preserves exact exponent integers and rejects out-of-range integers instead of rounding. This fixes maximum false acceptance and minimum false rejection around 2^53. Nonintegral custom/output values keep existing float64 semantics; numeric schema keywords retain the dependency's float64 representation. This is not arbitrary-precision validation or a relative `$id` fix.
- Added real RunToolCall input/custom/child-output regressions, int64/uint64 limits, exponent limits, nested-copy/typed executor preservation, string-reference and noninteger controls. Baseline local-ref integer regression fails before the fix; default targets race x3 passed1.254s; independent default/custom targets race x3 passed1.318s. Final `go test -race ./agent` passed (6.950s), `go vet ./agent` passed, and diff check passed. Independent bounded 5,000-sample rational-oracle comparison passed race x3 (1.127s), not a full fuzz campaign. No live provider, database, CI or deployment executed.

## 2026-11-14 — Preserve supported native Responses assistant phases (#1819)

- Reproduced assistant `phase` loss through a localhost Responses stream and history serialization/replay. OpenAI's [Codex prompting guide](https://developers.openai.com/cookbook/examples/gpt-5/codex_prompting_guide/) (checked 2026-11-14) describes assistant-item `commentary`/`final_answer` metadata and its replay requirement; no release date or universal model support is inferred.
- Record these two values in the existing V1 text signature for completed message items and terminal-only output. Replay only when provider, API, and requested model identities all match. Null, absent, unknown values and legacy signatures do not synthesize a phase. Synthetic message IDs, requested model identity, costs, user messages, and foreign history semantics are unchanged.
- Scope excludes a previously finalized item that omitted phase followed by a terminal copy introducing it later; no late-item reconciliation is added. This does not restore metadata already lost from saved histories, validate model behavior, or claim all provider terminal shapes are covered.
- Actual HTTP fixtures cover both Responses and Codex SSE, done plus completed and terminal-only output, both known phases and null/empty/unknown controls, serialized history roundtrip, native identity boundaries, unchanged synthetic IDs, and legacy/malformed signatures with unchanged source history. Final runtime: `go test ./pkg/pigo -race -count=1` passed (38.410s); `go vet ./pkg/pigo` passed. Final expanded target tests passed race x3 (1.366s). Independent static review and target race x3 passed (1.355s, before final legacy-only test additions). No live model, paid API, CI dispatch, or deployment.

### 2026-11-14 — Narrow late-phase enrichment follow-up to #1819

- Supersedes only the late-phase exclusion above: localhost fixtures demonstrate `output_item.done` omitting phase followed by same-ID `response.completed.output` providing it loses replay metadata. Four initial RED cases cover both APIs and both known phases. This is a synthetic protocol sequence, not an observed production incident. The official [output-message schema](https://github.com/openai/openai-python/blob/main/src/openai/types/responses/response_output_message.py) makes phase optional; the guide requires preserving supplied assistant phases but does not guarantee this precise timing.
- Fill only missing/null/empty phase from a known terminal value for a unique nonempty message ID. Keep unknown or existing nonempty phase unchanged. RawMessage editing preserves unknown signature fields and large integers; a new Content slice preserves prior snapshots. Done-only output keeps a private actual-emission index so no-phase histories keep their old public signature; ambiguous, negative, invalid or conflicting private/signature mappings are not guessed. No new events, changed text, identity, synthetic IDs, user/foreign replay policy or tool behavior.
- Tests cover added/done and done-only sequences, serialized replay, one text-end/one done, prior snapshots, unknown/absent phases, malformed/versioned signatures, unknown fields and >2^53 integers, duplicate terminal IDs, no-ID items and mixed private/signature ambiguity. Independent review found and prompted a mixed-identity guard; its original RED overlay and final target tests passed race x3 (1.466s). Final own target race x3 passed (1.716s); final full pkg/pigo race passed (40.364s) and vet passed. No live models, manual CI or deployment.

## 2026-11-14 — Preserve Google error finish-reason diagnostics (#7255)

- Localhost SSE reproduced `SAFETY`, `RECITATION`, `MALFORMED_FUNCTION_CALL`, `OTHER`, and an unknown finish reason becoming `StopReasonError` with an empty error message. Google's [GenerateContent FinishReason reference](https://ai.google.dev/api/generate-content#FinishReason), checked 2026-11-14, defines the first four as distinct outcomes; no publication date is inferred.
- Add the quoted provider-reported finish reason to `ErrorMessage` only when the existing mapping returns Error. No reason classification, retry policy, terminal event type, content, usage, requested model identity, or request configuration changes. Unknown values remain errors with diagnostics, not new recovery instructions. This covers the existing Google Generative AI provider, not an unimplemented Vertex adapter. Prompt-level no-candidate feedback and additional safety/finish-message metadata remain outside scope.
- Actual HTTP fixtures verify one request, exact text and usage preservation, unchanged requested identity and existing one-Done/no-Error-event lifecycle, known and unknown error reasons plus STOP/MAX_TOKENS controls. Final runtime full package race passed (39.977s) and vet passed; final expanded target race x3 passed (1.108s). Independent review and earlier target race x3 passed (1.204s). No paid/live model request, CI dispatch, deployment, or automatic continuation.

## 2026-11-14 — Honor explicit Google blocked/finish outcomes without content

- Adjacent to upstream #7255, localhost SSE reproduced two success-misclassification cases: a candidate with `finishReason: SAFETY` but no content, and no candidates with `promptFeedback.blockReason: SAFETY`. Both previously returned an empty successful Stop. The [official GenerateContent reference](https://aistudio.google.com/api-reference/generate-content) (checked 2026-11-14) defines a set prompt block reason as blocked with no candidates; no publication date is inferred.
- For no candidates, only an explicit nonempty block reason other than `BLOCK_REASON_UNSPECIFIED` now produces Error with its quoted diagnostic, following the existing provider-error early terminal path. For a candidate without content, honor its explicit finish reason using the existing mapper. Usage and response ID are applied first; the no-content candidate path keeps reading later metadata. No retry, safety-setting change, generated content, or reinterpretation of ordinary safety ratings.
- Null/empty/default feedback, usage-only frames and the existing empty-stream behavior remain unchanged. STOP and MAX_TOKENS retain Stop/Length. A prior streamed text followed by a content-less SAFETY terminal retains text and usage but becomes Error. Terminal events retain the existing Done(Error) convention, not a new Error-event contract.
- Independent master-base patch touches only the former early-return paths, not PR256's content-bearing diagnostic change. Interacts with PR245's existing reason mapper but does not duplicate its CONTINUATION mapping. No claim of complete blocked-response/Vertex support or aggregate PR validation.
- Final runtime full `pkg/pigo` race passed (40.103s), vet passed; final expanded target race x3 passed (1.330s). Independent static review found no blockers. No paid/live model, CI dispatch, deployment, or production configuration change.

## 2026-11-14 — Opt in to Google function parametersJsonSchema (#1398)

- This change is stacked on PR236's exact head e04e4521998d3fdd046547732ee8f49d928af740, reusing its GoogleGenerativeAICompat rather than redefining a competing type. The official [FunctionDeclaration reference](https://ai.google.dev/api/caching#FunctionDeclaration) documents parametersJsonSchema for JSON Schema and mutual exclusion with legacy parameters. Original upstream issue/comments read. Baseline serialized wire confirmed const/$defs/ref schema was placed in the legacy slot; no live rejection was reproduced.
- Add SupportsParametersJSONSchema *bool. Only explicit true uses parametersJsonSchema; nil/false preserve parameters. No endpoint/model-name guessing, catalog activation, schema rewriting, reference resolution, Vertex/Cloud Code Assist expansion, or promise that every JSON Schema keyword is supported. Preserve nil-schema empty-object default and clone the new pointer. Independent of the image opt-in from PR236.
- Actual local HTTP tests cover nil/false/true x full/nil schema, exactly one field/request, tool identity/description, unmodified source schema, clone isolation and no-tools/no-compat controls. Old runtime overlay failed both explicit-true cases; legacy cases passed. Final runtime full pkg/pigo race passed41.025s and vet passed; final expanded target race x3 passed1.313s. Independent review and target race x3 passed1.095s. No live calls, manual CI, merge, release or deploy.

## 2026-11-14 — Preserve failed-generation audit results without orphan model replay (#1139)

- Read upstream1139/960/1033 and distinguished host-malformed history from Go's own runtime. Actual localhost Chat stream with valid tool identity/arguments followed by an upstream error produced zero executions but one synthetic error result. The next user request replayed that result after filtering its failed assistant, creating an orphan. Independent reproduction confirmed this Go-specific path; no upstream maintainer claim is treated as proof that Go never creates synthetic results.
- Mark only `failUnexecutedToolCalls` results with typed `ToolResultPayload.Provenance = generation_failed_unexecuted`. Keep audit snapshots, events, JSON and storage records. The agent-to-pigo projection excludes only an exact marked/error/no-execution result uniquely paired to the current Error/Aborted assistant by call ID, original ID and name. Duplicate IDs are ambiguous even with different names; new user/assistant rounds reset the scope. Ordinary executed errors, legacy/unknown provenance and mismatches remain unchanged. No text-based inference, global ID deletion, pigo SDK history rewrite or old-record migration.
- Normal/gated Run and Continue/new-user recovery fixtures verify zero tool/gate executions, one preserved audit result/event, snapshot JSON restoration and no orphan in the next HTTP request. Boundary fixtures cover reused IDs, genuine execution metadata, unmarked/unknown/ambiguous records, original IDs, clone isolation and unchanged source history. The JSONL storage regression verifies one marked message survives close/reopen and detached Entry mutation, not a claim of every Engine Journal lifecycle.
- Custom models/serializers retain their existing audit-history contract and do not automatically gain this projection; see `docs/agent-unexecuted-result-projection.md`. Provenance is structured runtime metadata, not cryptographic authentication for imported JSON.
- Final runtime full race: agent 7.005s, pkg/pigo 43.420s; vet for both passed. Final expanded targeted race x3 passed: agent 1.211s, session 1.079s. Independent final-runtime target race x3: agent 1.160s, session 1.072s, no review blockers. No paid/live provider, CI dispatch, deployment, automatic retry or release.

## 2026-11-14 - Review and integrate open PRs #228-259

- Reviewed all 32 open drafts in three independent review sessions, then checked
  the integrated code. No existing review threads or CI checks were present;
  automatic CI remains disabled. No third-party dependency was added or updated.
- Fixed #243's reproduced duplicate terminal reasoning ID ambiguity with a
  uniqueness check and dual-API HTTP regression. Kept both overflow patterns,
  Anthropic model/cache diagnostics, and Responses phase/ciphertext backfills
  while resolving actual three-way conflicts. Preserved every original worklog
  addition; #258 follows #236 and must target master for final delivery.
- Windows Go 1.26.4 offline validation passed: targeted Chat/Responses/agent
  regressions; full race suites for pkg/pigo (41.821s), agent and all subpackages,
  mcp (8.907s), and internal/cli (1.182s); affected-package vet and diff checks.
  This includes Windows runtime credential-reader tests, not just cross-compiles.
- Prepared successive PR candidates for merge commits, with original-head and
  predecessor ancestry checks. Publication and merge use expected-head guards
  so reviewed code cannot be replaced by concurrent branch changes.
- No full-root/examples suite, live provider, UI acceptance, manual CI dispatch,
  release, downstream update or deployment. The primary worktree's uncommitted
  superagent/README.md edit is preserved.

## 2026-11-14 — Avoid synthesized xAI tool choice without tools (#8820)

- Baseline serialized request reproduces exact xAI Responses sending default tool_choice:auto without tools. The official xAI Responses no-tool example omits both fields. This is local wire evidence and upstream reports, not a paid/live backend rejection reproduction.
- Omit only the synthesized default for exact Provider=xai/API=openai-responses with no serialized tools, no native anchor, no previous_response_id and no explicit choice. Preserve explicit auto/none/required, other providers, inherited/dynamic tools and old server state. Do not infer by model/hostname or force tools:[].
- Eight actual localhost HTTP controls passed race x3 (1.186s). Final runtime full pkg/pigo race passed39.604s and vet passed. Independent target plus isolated late-tool/OpenAI-anchor controls passed race x3 (1.222s), static review no blocker. No live provider, CI dispatch, merge or deployment.

## 2026-11-14: Anthropic stop-reason diagnostics (upstream #4769)

- Reproduced with localhost HTTP SSE: `refusal`, `sensitive`, and an unknown reason already mapped to `StopReasonError`, but lost the upstream reason and returned an empty error message. Preserve the quoted reason on this existing error mapping in the shared Anthropic/Kimi parser. No change to stop categories, message-stop `Done(Error)` events, partial text, usage, requested identity, or retry behavior.
- Official Claude stop-reasons documentation confirms `refusal`: https://platform.claude.com/docs/en/build-with-claude/handling-stop-reasons (checked 2026-11-14; no publication date inferred). `sensitive` and unknown strings retain existing compatibility classification, without assigning new official semantics. No fallback, refusal bypass, or `stop_details` interpretation added.
- Baseline real-HTTP regression failed in 0.019s. Final-runtime full `pkg/pigo` race passed in 43.924s and vet passed. Final expanded targeted race x3 passed in 1.131s; coverage includes normal/length controls, exact text/usage/identity, one request and one terminal Done event, shared Kimi parsing, and no context-overflow classification for the tested reasons. No live requests, billing, CI, or deployment.
- Error messages are observable to host classifiers. Arbitrary unknown upstream strings can still match existing text-based classification rules; this patch does not promise otherwise or add automatic retry/compaction. No preservation of every refusal metadata field is claimed.
- Independent static review found no blocker; independent stop-diagnostic plus overflow target race x3 passed in 1.721s.

## 2026-11-14 - Review newly opened PRs #260-261

- After #228-259 merged, the final open-PR check found two new drafts. Reviewed
  their actual diffs and interactions against the merged code; no blocking defect
  or unresolved review thread was found. Integrated both with all worklog entries.
- #260 omits only synthesized tool_choice for fresh tool-free xAI Responses;
  explicit choices and inherited/anchored tools remain intact. #261 preserves
  Anthropic/Kimi error stop-reason diagnostics without changing classification.
- Windows Go 1.26.4: targeted combined race tests passed (1.205s), final pkg/pigo
  race passed (39.048s), vet and diff checks passed. Earlier agent/MCP/CLI results
  still cover unchanged code. No live service, CI dispatch, release or deployment.

## 2026-11-14 — Honor explicit Anthropic long-cache capability (#1377)

- Confirmed two builder-wire failures: an explicitly enabled proxy never received TTL 1h, while explicitly disabled direct Anthropic still received it. The existing AnthropicMessagesCompat.SupportsLongCacheRetention field was not read by request construction. The official [prompt caching guide](https://platform.claude.com/docs/en/build-with-claude/prompt-caching#1-hour-cache-duration) documents extended TTL and its extra cost; upstream issue/comments note non-Anthropic gateways may not support it.
- Consult this existing flag only when CacheRetentionLong was explicitly requested. True selects TTL 1h; false retains ephemeral caching without extended TTL. Nil keeps the existing endpoint-based behavior. Short/none requests and unrelated compat types are unchanged; no provider-name capability inference or hostname-policy rewrite. This is shared Anthropic-wire handling including Kimi only when the host explicitly supplies this compat type. Clone the newly active bool pointer to preserve model-copy isolation.
- True does not enable long caching by itself. Hosts must request CacheRetentionLong and verify endpoint support and pricing. No live model calls or cache charges were incurred. Builder serialization tests cover three provider identities, direct/proxy endpoints, long/short/none, nil compat/nil flag/true/false/wrong compat, plus clone isolation. Baseline two-case RED0.053s; target race x3 passed1.093s; final full pkg/pigo race passed38.729s and vet passed. Independent review result follows in the publication record. No deployment, merge, manual CI or release.
- Publication rebased onto fixed current master48959d0 after another party merged earlier PRs. Runtime patch is identical to original8854ddd (independent stable patch-id check), existing Google/Responses compat fields preserved; only worklog append conflict resolved by retaining both entries. Fresh full pkg/pigo race passed41.275s and vet passed; independent current-tree target race x3 passed1.122s. No claim this includes subsequent unobserved master changes.

## 2026-11-14 - Final review cutoff at PR #262

- Another session opened #262 during delivery. Included it as the final PR in
  this review batch; subsequent new PRs are outside this batch's cutoff.
- Reviewed the existing Anthropic long-cache capability override and pointer
  clone against current master, retaining Google/Responses compatibility changes
  and both new stop-diagnostic/tool-choice fixes. No blocker was found.
- Targeted Anthropic, CommandCode, cache, clone and xAI race regressions passed
  (1.938s) on Windows Go 1.26.4; pkg/pigo vet and diff checks passed. No additional
  full-suite repeat or live cache-billing/provider request was performed.

## 2026-11-14: Overflow-safe token threshold comparisons

- Isolated from master `4115596fa5ca3252a855f0960e52bfdbc8c73170`. Positive input/cache counts whose sum exceeds `int` range wrapped pricing-tier and context-overflow comparisons. Baseline boundary regressions failed in 0.058s.
- Compare nonnegative token components against a remaining threshold instead of forming an overflowing sum. Preserve configured rates, highest eligible pricing tier, exact threshold equality, and all cost-component calculations. Do not saturate or manufacture billed counts. `IsContextOverflow` retains its existing Input+CacheRead scope (not CacheWrite), Stop/Length conditions, and existing 99% Length threshold formula; it still only classifies, not retries or compacts.
- Negative input/cache components are not accepted as evidence for a tier or usage-based context overflow. This is not full usage validation: provider parsing/arithmetic and invalid monetary inputs remain separate concerns. Explicit error-text overflow classification is unchanged.
- Targeted race x3 passed in 1.402s, including exact big.Int comparison oracle across boundary combinations, MaxInt sums, negative components in each position, sorted-independent tier selection, and Length threshold equality/below-boundary through MaxInt. Existing cost/overflow target race x3 passed in 2.406s. No live provider, billing, CI dispatch, merge, or deployment.
- Final-runtime full `pkg/pigo` race passed in 44.326s; vet passed. Independent final target race x3 passed in 1.072s and static review found no blocker.
## 2026-11-14 — Reject invalid OpenAI Responses usage before arithmetic

- Validate negative token counts and overflowing cache-component/input-output sums before updating usage. Invalid frames produce typed parse failure `invalid_usage`; previously accepted usage remains intact. Preserve valid zero usage, existing small cache-exceeds-input clamping, rates, and service-tier pricing. This is not complete usage consistency validation and does not require reported total conservation.
- Apply the same terminal handling to Responses and Codex Responses. Invalid usage takes precedence over an upstream terminal failure to avoid treating corrupt accounting as a retryable upstream failure. Previously streamed text is retained; no automatic retry or extra request is introduced.
- Offline regressions cover negative fields, integer limits, unchanged valid boundaries and preserved earlier usage. Eight actual localhost SSE cases cover both APIs across completed/done/incomplete/failed, including previously streamed text and a real failed status/error. Independent enhanced target race x3 passed 1.126s. Runtime full pkg/pigo race passed 45.149s and vet passed before the test-only enhancement; the final enhanced-suite full pkg/pigo race passed 43.258s and vet passed.
- No live model request, billing, deployment, release, manual CI dispatch or merge.
## 2026-11-14: Reject invalid Anthropic usage snapshots

- Pinned to master `4115596fa5ca3252a855f0960e52bfdbc8c73170`. Local HTTP SSE reproduced negative counts and unrepresentable sums being accepted on both message_start and message_delta; baseline regression failed in 0.017s.
- Shared Anthropic/Kimi usage mapper validates the four independent nonnegative token fields and checks their sum before mutating usage or cost. Invalid snapshots return typed parse `invalid_usage`; the existing stream error path preserves partial content and the last valid usage snapshot. That retained snapshot is not a claim of complete final accounting. Invalid initial usage stays unreported. No saturation, inferred charges, retry, or model/cost identity changes.
- Preserve Anthropic's uncached input semantics: zero input with cache reads/writes is valid, and cache counts are not bounded by input. Delta omission retains prior fields, while explicit zero overwrites them. Maximum representable total is accepted.
- Final targeted race x3 passed in 1.912s: ten actual HTTP invalid start/delta cases, one request/one error event/no Done, prior nonzero cost and text preserved, valid maximum/all-cache cases, and Anthropic/Kimi delta-presence controls. This patch does not validate other providers or multi-request hosted-tool aggregate addition. No live provider calls, paid requests, CI dispatch, merge, or deployment.
- Final-runtime full `pkg/pigo` race passed in 42.157s; vet passed.
- Independent final target race x3 passed in 1.322s; static review found no blocker.
## 2026-11-14: Reject unrepresentable Google usage snapshots

- Reproduced candidates+thoughts integer overflow and cached content greater than prompt producing negative uncached input on master4115596 with synthetic fixtures, not production traffic. Validate all raw token fields as nonnegative, cached<=prompt and representable output sum before changing usage. Official Gemini UsageMetadata documents promptTokenCount as including cached content: https://ai.google.dev/api/generate-content#UsageMetadata . No total conservation heuristic or provider count guessing is added.
- Invalid snapshots produce typed parse/invalid_usage, retaining earlier emitted text and any prior valid snapshot, without automatic retry. Prior usage on an error is partial evidence, not verified final billing. Legal zero/all-cache/exact-MaxInt and independent provider total semantics remain unchanged.
- Direct arithmetic plus actual localhost SSE tests cover with/without prior valid usage, partial text, one request, one error and no done. Target race x3 passed1.079s; full pkg/pigo race43.337s and vet passed. No paid/provider/production tests or deployment; remaining provider arithmetic has separate patches/audit.
## 2026-11-14 — Reject invalid Chat Completions usage arithmetic

- Pinned base4115596. Baseline RED showed two individually representable MaxInt cache counts wrapping subtraction into Input10 and a plausible Total11, replacing a prior valid snapshot. This is offline synthetic accounting evidence, not an observed invoice or charge.
- Chat usage now rejects negative supplied counts (including ignored alias fields), malformed/out-of-range typed count JSON, and unrepresentable cache/total sums as response_parse_error/invalid_usage before mutating Usage or computing cost. Both top-level and choice-local usage paths propagate that typed failure. Preserve already accumulated content and the last valid usage snapshot; retained UsageReported is evidence of a previous reported snapshot, not confirmation of complete final accounting after an error.
- Preserve existing nonnegative cache-alias priority, explicit cache-miss override, small cache-greater-than-prompt clamp, absent/null zero defaults, provider-total discrepancies and xAI exact-total reasoning reconciliation. No guessed totals, saturation, default equality constraint or retry changes. Six older xAI cases that explicitly accepted negative counts or overflowing totals now assert rejection; ordinary/max-exact/ambiguous but representable cases remain covered.
- Tests cover MaxInt exact and overflow, invalid first snapshot, prior snapshot retention, negative primary/secondary counts, out-of-range JSON, both SSE usage positions, exact partial text/identity, one error/no done and one request. Final runtime full pkg/pigo race passed45.381s and vet passed. Final expanded targeted race x3 passed2.665s. Independent static review and target race x3 passed1.193s with no blocker. No live providers, paid requests, CI dispatch, deployment or release.
## 2026-11-14: Checked Anthropic hosted-request usage aggregation

- Pinned master `4115596fa5ca3252a855f0960e52bfdbc8c73170`, separate from snapshot-validation PR265. Local HTTP reproduction used two individually representable request usages whose cumulative total exceeded int range. Baseline continued into a third request and returned negative aggregate counts with a successful Stop (RED 0.041s).
- Check all five cumulative integer fields before any addition. A negative operand or overflowing sum returns typed parse `invalid_usage_aggregate` without saturating, guessing charges, or replacing the prior aggregate. The loop stops before sending the next request or emitting continuation lifecycle for that round; it does not pretend the model completed successfully. The already completed second request is not undone.
- Preserve current content, earlier hosted execution records, and the prior aggregate/cost in Usage. Add bounded `anthropic_usage_aggregate` diagnostic evidence containing previous/request usage snapshots: fixed decimal-string count and original cost fields, no response/prompt/tool body. These strings survive generic Context serialization exactly; they are diagnostic evidence, not a new billing API. Scope explicitly says previous requests only, so retained Usage is not represented as the complete final bill.
- Valid addition still sums independently computed per-request costs, rather than repricing all requests at a cumulative tier. This does not replace provider-specific snapshot validation or validate arbitrary cost configuration.
- Final targeted race x3 passed in 1.832s, covering two-request/no-third behavior, previous execution/current content, one terminal error/no Done, clone+Context JSON round-trip exact counts above 2^53, bounded diagnostics, each integer field's overflow, negative operands, exact MaxInt acceptance, and existing valid multi-round usage/cost behavior. No live requests, paid calls, CI dispatch, merge, or deployment.
- Final-runtime full `pkg/pigo` race passed in 54.780s; vet passed. Independent static review found no blocker.
## 2026-11-14 — Check CommandCode Generate usage before conversion and arithmetic

- Reproduced invalid usage replacing a prior valid snapshot and double-cache subtraction overflow (baseline RED 0.008s). Added usage-only nonnegative integer conversion with finite/integral float validation and an exclusive int upper bound; metadata conversion is unchanged. Absent/null fields retain existing defaults, explicit noCacheTokens zero overrides derived input, and valid small cache-over-input still clamps derived input to zero.
- Check cache and final token sums before mutation. Generate finish errors become typed parse invalid_usage while retaining partial text and prior valid usage. This is the Generate backend, not native Chat/Responses routing. Default JSON float decoding may already round integers above 2^53; this change does not claim to recover those digits.
- Initial HTTP fixture incorrectly selected native Chat through public Stream and failed missing_terminal; corrected it to the existing explicit Generate test helper. Corrected target race x3 passed 1.602s; independent enhanced usage target race x3 passed 1.169s. Final full pkg/pigo race passed 48.902s and vet exited successfully. No live provider, billing, release, deployment or manual CI dispatch.
## 2026-11-14 — Prefer exact authorized tool names in discovery (#11331)

- Reproduced upstream earendil-works/pi#11331 on master4115596 without a model request: searching the full `mcp__app__thread_read` name with limit1 returned another tool whose shorter description had a higher BM25 score (RED0.005s).
- Prioritize exact case-sensitive full names among existing BM25 candidates before truncating to the requested limit. Namespace filtering and caller-provided authorized catalogs still run first. Remaining BM25 scores and ordering are unchanged; Score is still the BM25 score, not an invented boost. No suffix aliases, case-insensitive exact matching, hidden-tool inference, or Chinese segmentation change. Empty/tokenless queries retain their existing behavior.
- Regressions cover exact top1, namespace exclusion, absent authorized tools, alias/case controls, unchanged scores and remaining ordering; actual sandbox searchTools returns the intended name without executing it, and managed tool_search cannot disclose/load a hidden exact-name tool.
- Target race x3 passed codemode6.186s and agent/toolset6.164s; final-runtime full race passed codemode38.078s and agent/toolset11.894s, both vet passed. Only local fake tools/localhost fixtures, no live provider, CI dispatch, merge or deployment. Independent review is recorded with the PR publication.
## 2026-11-14 — Preserve Anthropic OAuth tool identity (#10836)

- Reproduced local builder/helper failures: task/Task both became Task, and a custom Foo reply incorrectly resolved to foo. Upstream issue/comments describe the same casing collision. This is local protocol evidence, not a live OAuth service test.
- Reverse-map only a unique exact sent name first, then a unique case-insensitive compatibility match; match actual trimmed outgoing names while returning the original logical name. Reject duplicate normalized OAuth tool declarations with typed SDK invalid_tool_names before HTTP, and recheck final payload names when OnPayload is present. No generated aliases or API-key behavior changes. Hosted builtin_function names are checked through their actual nested function field; distinct hosted names are not mistaken for duplicate empty names.
- Deliberate compatibility boundary: colliding original declarations must be fixed in Context.Tools; OnPayload cannot rescue them by deleting/renaming one. Arbitrary hooks that otherwise change tool identities remain responsible for consistent logical mapping. No automatic inference of hook rename intent. The normal no-hook path checks typed tools without reserializing or reparsing the full conversation.
- Regression coverage includes both declaration orders, case-distinct custom names and actual SSE reply identity, builtin normalization, unique compatibility fallback, unknown names, original collision with deleting/renaming hooks, post-hook collisions including nil-returning slice mutation, hosted/custom collisions, API-key controls and zero HTTP on rejected requests.
- Validation history: baseline RED0.007s. An initial full run failed existing TestAssistantMessageEventStreamReportsDroppedDeltaEvents's 2-second producer deadline; another failed the new hosted fixture because its model omitted the capability, corrected without changing unrelated code or increasing timeouts. The dual-guard full package race then passed48.902s and vet passed. Final optimized-runtime and independent review results are recorded below. No paid/live requests, CI dispatch, release, deployment or merge.
- Final optimized runtime: full pkg/pigo race54.239s and vet passed; final expanded target race x3 passed1.418s. Independent optimized-runtime target race x3 passed1.886s with no blocker. These reruns do not establish the earlier unrelated timing failure cannot recur.
- Final compatibility refinement retained the original strings.ToLower comparison rather than broadening Unicode aliases with EqualFold; long-s/S negative control added. Exact final source full pkg/pigo race passed48.391s and vet passed, targeted race x3 passed1.534s, independent final target race x3 passed1.753s with no blocker.
## 2026-11-14 — Preserve OAuth challenge boundaries around quoted backslashes

- Reproduced a reachable MCP OAuth bug with go-sdk v1.8.0: combined Basic realm ending in an escaped backslash followed by Bearer parameters loses the challenge boundary. Actual localhost Authenticate returned only offline_access instead of requested write on 401; the same valid insufficient_scope challenge was rejected on 403 (baseline RED 0.044s). No real credentials or external authorization were used.
- The latest stable release is still v1.8.0. Official main resource_meta.go blob b71371f4aeb987f61d5acfed09101900aa01149f already has a quoted-pair fix, while release blob75066345 does not. Do not upgrade the whole unreleased SDK. Independently implement RFC9110 sections5.6.2/5.6.4/11.6.1 list boundaries at the explicit 401/403 Authenticate entry. Clone response headers and split challenges without rewriting parameter bytes, order, values or multiple Bearer entries; leave SDK parsing and issuer/resource/PKCE/scope validation intact. Unterminated quoting fails with a generic public configuration error, not challenge content.
- Covers combined/multiple fields, quoted commas, odd/even backslashes, escaped quotes, real401/403 custom metadata, Basic-only scope isolation, wrong issuer/no exchange and malformed quoting. BWS parameter parsing and token68 remain separate existing SDK limitations; this wrapper does not claim broader parser support or change retry/auth policy. No module-cache changes, new credentials, vendor restriction bypass, or third-party repository post.
- Final full mcp race passed8.684s and vet passed. Final own target race x3 passed1.254s; independent final target race x3 passed1.287s with no blocker. Earlier test failures were recorded and corrected: BWS incorrectly expected full SDK support, and scope order is nondeterministic so the fixture now checks an exact sorted scope set plus one authorization request. No default semantic relaxation to make tests pass. No CI dispatch, merge, release, deployment or paid provider call.
## 2026-11-14: release Agent run ownership when a host listener panics

- Investigated upstream pi #11065 (TS preflight callback busy-state leak) and
  independently reproduced the analogous Go synchronous event-listener path:
  host recovery previously left Prompt/Continue permanently busy. The new
  fourteen-case matrix fails against the previous Agent implementation.
- Prompt/Continue now defer owner-checked interrupted-run cleanup. The original
  panic propagates, its run context is canceled, running/UI transient state and
  idle waiters are released, and a stale cleanup cannot affect a successor.
  Snapshots and queued input are not rewritten; no fabricated successful result
  or automatic replay is introduced.
- A per-model-stream context permits exceptional cancellation before Close;
  normal Close then Wait and error handling remain unchanged. Custom Close must
  honor cancellation and not panic. This is not forcible goroutine termination.
- Linux Go 1.26.10: focused race x3 passed 1.264s; full agent race passed 9.650s,
  full agent/session race passed 28.936s; vet for both packages passed. Tests
  cover Prompt/Continue event positions, exact panic propagation, retained
  snapshots/queues, stale ownership, cancellation callback reentry, single Close,
  normal Close-before-Wait, and exceptional cancel-before-Close.
- Hosts must reconcile possibly executed tools before continuing a recovered
  panic. Idle does not certify that interrupted work had no effects. No live
  providers, paid calls, CI dispatch, merge or deployment performed.
- 2026-11-14: Fixed dedicated DeepSeek same-model reasoning replay (related upstream pi #3636). The adapter previously moved reported thinking into ordinary assistant content and omitted reasoning_content; an offline actual HTTP request reproduced the contract loss (RED 0.009s). Preserve surviving same-model non-redacted reasoning in its own optional wire field, concatenated in original order without trimming/separators; preserve the existing provider/API/requested-model identity transform and foreign-text downgrade, explicit signed-empty versus absent semantics, original text joining, and history immutability. ResponseModel remains diagnostic only. Added localhost replay and identity/presence controls plus a scope note. Final runtime complete pkg/pigo race passed 46.268s and vet passed; independent reviewer target race x3 passed 1.080s with no runtime blockers. No live DeepSeek/API billing validation, no generic Chat/model/price/retry changes, no CI dispatch or deployment. Subsequent test-only strengthening asserts one assistant and retained tool-call ID.
## 2026-11-14 — Dedicated Mistral usage validation

- Reject negative prompt/completion/total token counts and unrepresentable prompt+completion sums before mutating Usage or calculating cost; return typed parse/invalid_usage. Preserve the earlier valid snapshot and partial text on a later invalid chunk. Do not repair reported total, infer cache/audio formulas, or change valid rates/usage semantics.
- Official Mistral Python UsageInfo (blob e8978e8522246ca127853f907968f290635783a3) defines the three integer fields with zero defaults: https://github.com/mistralai/client-python/blob/main/src/mistralai/client/models/usageinfo.py . Localhost baseline regression failed in 0.009s: output -4 and total -1 replaced valid usage and finished successfully. This is synthetic corrupt accounting, not a measured production billing incident.
- Final target race x3 passed 1.129s; independent review/target race x3 passed 1.256s with no blockers. Full pkg/pigo race passed 46.695s and vet passed. Runtime applies cleanly atop independent Mistral EOF fix #280; that application check alone is not full combined acceptance. No live calls, fees, CI dispatch, merge, or deployment.
## 2026-11-14 — Mistral thinking request schema

- Encode each existing nonblank ThinkingContent as a thinking chunk with required thinking:[{type:text,text:...}] rather than an invalid top-level text member. Official SDK ThinkChunk blob772339d5ce77f5201bbb438fa275939bdd33dca6 and ContentChunk union blobdc34ed6d4aa6d1282cd58ed69827d3868dd28522 provide exact schema evidence: https://github.com/mistralai/client-python/blob/main/src/mistralai/client/models/thinkchunk.py .
- Found while auditing upstream #10080. This is only the concrete schema repair, not a claim that multiple leading thinking chunks are accepted. Do not merge/reorder blocks or invent signature replay policy: old signature omission remains, original history and nonblank text bytes remain unchanged. No new parser capability is implied.
- Actual localhost outgoing request baseline RED0.010s. Initial targetrace3 1.095s; independent review/race3 1.399s no blockers. Final runtime full pkg/pigo race49.590s + vet passed; final additional user text/image controls targetrace3 1.136s. No paid/live calls, CI dispatch, merge or deployment.
- 2026-11-14: Fix explicit-null nullable union validation (#7328). A recursive non-coercing probe runs only for actual nil union values; preserve nil when anyOf accepts it or exactly one oneOf arm does, reject multiple native oneOf matches, otherwise retain prior coercion. Non-null branch-order coercion and the original validation_test.go remain unchanged. Actual Agent RED showed anyOf executing with 0 and oneOf refusing to execute null (0.010s). An initial broader native-value proposal failed the existing int-to-string anyOf contract during full tests; it was narrowed rather than changing that old expectation. Final runtime full race: pkg/pigo 43.881s, agent 8.774s; vet passed. Final strengthened target race x3 (including nil oneOf[number,string] fallback control): 1.801s / 1.304s; independent narrow-version review target 1.453s / 1.159s. Supported lightweight schema subset only; no broad schema semantics, historical recovery, provider calls, CI dispatch or deployment.
## 2026-11-14 — Mistral nested thinking stream deltas

- Parse official delta.content ThinkChunk.thinking text children through the existing thinking accumulator, instead of dropping them. DeltaMessage blob6ce4da3f403751ecda225962d31fc448a5b2a2d6 uses the ContentChunk union: https://github.com/mistralai/client-python/blob/main/src/mistralai/client/models/deltamessage.py . Actual localhost RED0.009s returned only answer text despite nested reasoning.
- This is text-only nested decoding. References/tool references/signatures remain unsupported and are not fabricated as text. Existing single thinking/text accumulators preserve first-occurrence indices and per-kind bytes, not arbitrary interleaved-block order. No deduplication guess when legacy reasoning_content and nested content coexist. Missing/null/non-array thinking retains the old top-level text compatibility fallback, not an official schema claim; valid arrays use the new path.
- Final targetrace3 1.209s; independent final nested/legacy race3 1.598s and empty control1.085s, no blockers. Final runtime full pkg/pigo race42.170s + vet passed. Earlier41.979s was before compatibility refinement and is not the final acceptance result. Snapshot controls verify early partials stay unchanged and empty/nonstring children do not create blocks.
- Isolated combination with Mistral #280/#281/#282 passes targetrace3 1.143s, including stream->Context JSON restore->second HTTP request replay. This is targeted combination verification, not full combined acceptance. No live provider/fees, manual CI dispatch, merge or deployment.
## 2026-11-14 — Codex WebSocket nested error diagnostics

- While following upstream #10205 (reset timing not established), reproduced the more basic documented WS error envelope losing its nested message/code/type and returning only "error". Actual local WS RED0.010s, one request. Official examples: https://developers.openai.com/api/docs/guides/websocket-mode . No guessed reset time is added.
- Enable nested-field extraction only in Codex WebSocket state. Preserve existing nonblank top-level message/code as a group; otherwise use nested string message/code/type as a group. Do not mix provider error type with envelope type, copy raw/status/headers, manufacture HTTP status, or extend retry/fallback. SSE retains prior behavior (including generic nested errors), avoiding accidental retry expansion from newly exposed busy text.
- Existing ProviderFailure fields remain private, untrusted, potentially sensitive diagnostic strings, not sanitized public output. This is not a new WebSocket size-limit feature. No truncation policy added.
- Final author targetrace3 1.222s includes nested busy503 AutoWS1request/nofallback, unchangedSSE1request, legacy/both-shape/malformed/partial controls and one error/no done. Independent final matrix race3 1.270s with no blockers. Full pkg/pigo race42.866s + vet passed. No live/paid requests, CI dispatch, merge or deployment.
## 2026-11-14 — Preserve Chat URL query and fragment components (pi #2528)

- Actual localhost HTTP regression reproduced deployment base and complete endpoint queries receiving the appended endpoint inside their query, including loss of a trailing query slash (RED 0.025s).
- Only URLs containing query/fragment enter component-based path suffix resolution. Preserve escaped path bytes, duplicate/query ordering, ForceQuery and fragments without path cleaning or host/auth changes. All URLs without query/fragment use the unchanged legacy resolver; malformed/opaque URLs retain its old fallback.
- No automatic Azure detection, API version/header inference, Responses translation or fragment workaround. Other provider resolvers are separate and unmodified. This is not full Azure support or a live Azure test.
- Final target race x3 passed 1.083s; independent final target race x3 passed 1.083s with no review blocker. Full pkg/pigo race passed 42.810s and vet exited 0. Tests cover real HTTP query preservation and default/legacy/encoded path/fragment/malformed/opaque controls. No real provider call, CI dispatch, merge or deployment.
## 2026-11-14 — Preserve dedicated DeepSeek URL components

- Independently reproduced query corruption in the dedicated DeepSeek provider with actual localhost requests: base and complete endpoint queries absorbed the endpoint suffix (RED 0.014s). Related bug class to pi2528, not a claim of an actual DeepSeek service incident.
- Only query/fragment-bearing inputs enter the parsed-path wrapper; preserve raw query/escaped path/fragment without cleaning. Root default remains /chat/completions, never adds /v1. No-query and malformed/opaque inputs keep legacy behavior; this is not new URL validation. No credentials/header/provider/retry changes.
- Final runtime full pkg/pigo race passed42.448s and vet exited0. Final test-only Authorization/one-request assertions passed target race x3 1.111s. Independent runtime target race x3 passed1.122s and final static review found no blocker.
- In a separate detached tree based on the earlier277–279 integration90b13c8, applied only this runtime diff plus tests; no source conflict or full-file overwrite. Two actual HTTP rounds verify exact query alongside reasoning replay, normal completion, EOF failure and invalid usage. Combined targeted race x3 passed1.380s; not a new full combination suite. No remote merge, CI dispatch, live provider, release or deployment.
## 2026-11-14 — Ordinary Responses query URL preservation

- A synthetic localhost regression on master 4115596 reproduced lost query
  parameters for a base URL and a duplicated `/responses` path for a full
  endpoint URL (race RED 0.047s). This is separate from Chat URL handling.
- For valid absolute HTTP(S) URLs containing a query or fragment only, build the
  endpoint by URL components and pass the absolute URL to the existing SDK's
  public `Client.Post`. Preserve raw query bytes/order/duplicates, forced empty
  query, encoded path, origin/userinfo and fragment semantics. No-query,
  relative, opaque and malformed inputs retain the original SDK path. No new
  whitespace trimming, Azure routing, credentials, HTTP implementation or retry
  policy. Fragments remain client-side, not part of the HTTP request target.
- Verified the pinned official openai-go v3.35.0 public client and request
  resolution implementation: [Client.Post](https://github.com/openai/openai-go/blob/v3.35.0/client.go)
  and [request configuration](https://github.com/openai/openai-go/blob/v3.35.0/internal/requestconfig/requestconfig.go).
  `WithQuery` sets/encodes query values and is intentionally not used because it
  would alter duplicate parameters and encoding.
- Final targeted race x3 passed (1.521s), including actual request URI, custom
  HTTP client, response observer, unchanged synthetic auth/header and bounded
  retry controls. Independent target race x3 passed (1.677s), with no blocking
  review findings. Full `pkg/pigo` race passed (45.569s); package vet and diff
  checks passed. No live provider, real credential, paid request or deployment.
## 2026-11-14 — Preserve explicit CommandCode Generate URL queries

- Actual localhost Generate backend regression reproduced both provider/v1 and complete alpha/generate URLs absorbing the appended suffix into query (RED0.013s). Tests use the explicit Generate test helper rather than the public default native Chat route.
- Only explicit query/fragment-bearing bases use parsed escaped-path suffix replacement. Preserve provider/v1 -> alpha/generate behavior, raw query, escaped path and fragment. No-query/default configuration and malformed/opaque handling stay legacy; discovery, native Chat/Responses, auth headers, retries and vendor identity/user-agent are unchanged.
- Final target race x3 passed1.116s, independent target race x3 passed1.100s and static review no blocker. Full pkg/pigo race passed41.927s and vet exited0. Real HTTP tests verify exact URI, explicit fixture Authorization and one request; component controls cover ForceQuery, duplicates, escaped slash, fragment, custom path and legacy fallback.
- Synthetic localhost requests only. Not a claim of real CommandCode outage or new URL validation; no live model, credentials discovery, CI dispatch, merge, release or deployment.

## 2026-11-14 — Sequential Agent listener panic result preservation (upstream #9599)

- Stacked on PR #275's run-owner cleanup; only the explicitly sequential Agent facade retains already finalized root tool results in its in-memory snapshot before propagating an external listener panic. Results are copied before listeners, scoped to the current assistant batch, and omitted when already committed by normal MessageEnd. Normal event order/commit timing is unchanged; no new events or automatic retries.
- Permission rejection and after-hook failure remain final errors. Child summaries, parallel mode (including forced-sequential individual tools), raw Engine calls, durable journals and unfinished calls are excluded. A retained snapshot can still have unmatched calls and is not a safe replay/resume guarantee. Continue rejects assistant-tail/pending snapshots under the existing contract; no speculative resolver reinitialization was added.
- Old PR275 baseline regression RED (0.008s): listener panic at first/second tool end or second start loses completed results. Final focused tests passed race x3 (1.271s); independent review plus additional MessageStart/after-hook failure overlay passed race x3 (1.135s), and those two cases were then incorporated into permanent tests.
- Final `go test -race ./agent/... ./superagent/...` and `go vet ./agent/... ./superagent/...` both exited 0, including agent 16.531s, agent/session 39.125s and superagent 48.921s. Linux offline fixtures only; not full repository, no live model, remote CI dispatch, merge or deployment.
## 2026-11-14 — Explicit host-selected retained-thinking projection (#9391)

- Added State/Session.ProjectContext as a separate model-facing opt-in; existing Context, PrepareRun, journals and default behavior are unchanged. The host supplies the actual resolved Anthropic target and explicitly selects prefix-bound thinking handling; no model-name inference, beta/body binding controls, automatic retry or native API compaction support.
- Only exact API/provider/model assistants in the latest host-compaction retained tail lose whole thinking/redacted parts. Subsequent thinking, source summary/history, tool calls/results and their ordering are preserved. Incomplete source identity, unknown affected parts and turns without remaining nonblank text/tool calls fail closed. Known foreign identities remain unchanged and are not guaranteed by this projection. Images cannot keep an Anthropic assistant turn usable by themselves.
- Official basis: https://platform.claude.com/docs/en/build-with-claude/compaction-thinking-blocks and /preserved-thinking/prefix-checks, read 2026-11-14. This is distinct from pending typed binding capability11610/10954 and outside PR263–290 integration. No real signature acceptance, paid API or deployment validation.
- Independent review caught image-only assistant content being skipped by the provider: explicit regression RED0.022s, fixed before final tests. An intermediate new tool-pair test incorrectly compared pre-storage objects rather than the stored JSON-normalized baseline; corrected test only. Independent wire test initially assumed every user content was an array; corrected to accept string user content. These intermediate failures are not hidden or reported as final green.
- Final runtime complete agent/session race count1 PASS20.751s and vet exit0. Independent final scope/storage race×3 PASS1.215s; actual Agent→Pigo→Anthropic localhost wire race×3 PASS1.338s. Long-term tests include JSON restore, branches/latest compaction, exact source immutability (MemoryStorage.Log and State), tool-only pairs and large arguments, redacted removal, later thinking retained, and one actual HTTP request. Not a root-module full-suite run; earlier partial/full passes predate the final image guard and are not final acceptance evidence.
## 2026-11-14 — Anthropic/Kimi URL query and fragment preservation

- Both ordinary Anthropic Messages and the Kimi hosted request entry use a narrow component-aware suffix builder only for absolute HTTP(S) BaseURLs containing query/fragment. Preserve raw duplicate/query signature bytes and encoded path separators; fragments remain off HTTP request targets. Existing no-query, malformed, opaque and relative behavior remains; no /v1 auto-deduplication, auth, body, retry or billing change.
- Localhost baseline RED0.010s showed /v1/messages appended into the fragment and never reaching the server for both providers. Initial incomplete patch changed only the hosted entry, caught by the same red fixture; ordinary entry then fixed. Independent trailing encoded slash RED0.008s caught decoded-path trimming; final path derives from the escaped path and preserves %2F. A fixture initially assumed Kimi Bearer auth; corrected to its existing x-api-key contract, without product auth changes.
- Final 12-case real HTTP matrix plus component controls race x3 PASS1.412s; independent expanded target race x3 PASS1.538s. Full pkg/pigo race count1 PASS40.642s and vet exit0. No live calls, fees, CI dispatch, deployment or merge. #10992 original catalog mismatch is separately already absent from Go builtins (catalog probe race3 PASS1.028s); this patch fixes the independently reproduced URL component bug, not remote catalog metadata.
## 2026-11-14 — Google streaming base query routing

- Confirmed with localhost HTTP that a Google BaseURL query swallowed the endpoint into the query, while a fragment swallowed both endpoint and SSE selector. Baseline regression failed in 0.019s; normal no-query routing passed.
- For absolute HTTP(S) bases with `?`/`#`, append the existing endpoint suffix to EscapedPath and retain RawPath/RawQuery/fragment. No-query and invalid/opaque/relative bases keep legacy construction. No model-ID, default-base, discovery, authentication or retry changes.
- Preserve all original query bytes. Append `alt=sse` when decoded alt is absent; retain existing alt only when every value is exactly sse. Conflicting/empty alt and unparsable query fail locally with SDK `invalid_stream_query`, without echoing query data or making HTTP requests. This is the explicit SSE transport contract, not silent parameter overriding.
- Final targeted race x3 passed in 1.114s; complete pkg/pigo race passed in 40.087s and vet exited 0. Tests cover actual HTTP path/query/auth/one-request success, zero-request rejection with typed failure, encoded trailing slash/key, duplicate parameters, ForceQuery/fragment and legacy controls. Only synthetic keys and localhost; no live provider or billing validation, no CI dispatch.
- Independent read-only review plus overlay boundary controls passed race x3 in 1.320s (encoded path slash, trailing query marker, encoded SSE value/key, duplicate empty/mixed-case/space alt and legacy trimming). No blocking findings.
## 2026-11-14 — Owned provider HTTP redirect origin guard
- Independently reproduced 307/308 cross-host and cross-port forwarding of synthetic API-key/custom headers and replayable body through the library-owned default client (baseline four-case RED 0.015s). This is not attribution of an Undici advisory to Go.
- Limit only the nil-base provider client's redirects to the initial HTTP origin (scheme/hostname/effective port), preserve ten-hop limit, reject userinfo, and compare IPv6 zone hostnames exactly. Return ErrUseLastResponse without introducing a blocked-Location url.Error. Explicit client policy remains unchanged; same-origin redirects retain method/body/headers. Document compatibility impact and separate WebSocket/discovery/auth paths outside scope.
- Actual localhost provider controls confirm blocked destination zero requests and Error outcomes; existing original-origin retry-by-error-body remains unchanged. Do not claim response bodies/headers are sanitized or that the initial request was unbilled. Synthetic downgrade transport and official Go client source cover the scheme boundary without real credentials or services.
- Final runtime full pkg/pigo race passed 42.970s and vet exit0. Final test-only expanded target race x3 passed 1.172s; independent origin/explicit-client review target race x3 passed 1.536s. An intermediate added HTTPStatus assertion was too broad for dedicated DeepSeek/Mistral existing metadata and corrected in tests without changing runtime. Earlier malformed test-brace compile failure was fixture-only. No live provider, CI dispatch, merge or deployment.
## 2026-11-14 — CLI OAuth token exchange redirect containment

- Clone the token exchange HTTP client and reject redirects locally, including same-origin hops; do not mutate the caller/default client, its transport, timeout or cookie jar, or public provider streaming policies. Authorization-code/verifier forms cannot be replayed to a redirect target.
- Return a numeric-only status diagnostic for 3xx without decoding body or exposing Location. A malformed Location can fail inside net/http before the redirect callback; exchange request errors now have fixed public text while retaining Unwrap for cancellation/error identity. The underlying chain is host-private and can contain sensitive server metadata; callers must not log it indiscriminately.
- Offline fake-transport baseline confirmed 307/308 cross-host and downgrade replay of synthetic form fields. Final tests cover 301/302/303/307/308, same/cross-origin/downgrade, nil and explicit clients, preserved caller callback/global client, successful exchange, cancellation/deadline identity and malformed Location. No browser, real credentials, login or network calls.
- Final targeted race x3 passed (1.043s); full internal/cli race passed (1.352s), vet passed. This is not a full-repository or live OAuth validation.
## 2026-11-14 — Explicit low-level Retry-After policy
- Upstream10601 concerns TS agent retries; independently confirmed related Go HTTPStreamClient delay behavior with a localhost429 Retry-After30 fixture that repeated before a2second context deadline (current-behavior race3 PASS1.054s). RFC9110 waiting guidance does not itself add retry permission.
- Add only low-level exported HTTPStreamClient RespectRetryAfter opt-in (defaultfalse) and RetryAfterMaxDelay finite header-wait budget (<=0 defaults30s). Only an already eligible HTTP response retry is considered. Missing headers retain old backoff; valid seconds/HTTP-date wait max(existing capped backoff, hint), while duplicate/malformed/overflow/over-budget values return originalHTTPerror without earlier retry. Past dates contributezero. Cancellation and nextrequest context retained.
- No Stream/StreamSimple/provider-option plumbing, no agent-level automatic recovery, no altered network/SSE retry eligibility, no change to separate Responses/CommandCode/Kiro loops. Two delay caps and original-error priority documented.
- Final target race3 PASS4.360s including actual1second floor despite1ms old cap, missingheader budget independence, custom503 denial, cancellation single-send, originalstatus/body and extremevalue controls. Independent expanded review race3 PASS4.617s. Full pkg/pigo race PASS42.582s and vet exit0. No paidmodel/realcredential/CI dispatch/merge/deploy.
## 2026-11-14 — Opt-in search description byte budgets (pi #12165)
- Add nullable SearchOptions.DescriptionBudget and explicit sandbox descriptionBudget object. Absent budget preserves search results; nonnegative per-match/aggregate UTF-8 byte ceilings project marked prefixes only after full-text ranking/topK. Zero omits nonempty descriptions; names, namespaces, scores and authorized catalog stay unchanged. No token/JSON-total guarantee or automatic semantic summary. describeTool retains full guidance/schema; callers must read omitted contract before execution.
- Update default codemodetool guidance to advertise the opt-in argument (this prompt text changes, although nil-budget SearchTools result wire does not). Agent/toolset does not automatically enable budgets. Invalid/null/incomplete sandbox limits fail with bounded errors; ordinary duplicate-key JSON semantics remain unchanged.
- Offline tests: full codemode race 30.640s, agent/toolset race 9.463s, vet exit0; final default-guidance agent/codemodetool full race19.027s and vet exit0. Independent target+overlay race x3 7.207s and static review passed. Original target race x3 6.162s; no preexisting bug RED claimed for this explicitly new opt-in feature.
- Isolated integration with exact-name ranking PR270/local e693ce69: ordinary patch context did not apply; standard git apply --3way cleanly retained both features, no manual runtime changes. Combined targets codemode7.746s/toolset5.841s passed race x3; added single-call exact-name+zero-budget+namespace exclusion integration control passed separately. PR271 is OAuth identity, not ranking. No remote merge, CI dispatch, deployment or live provider calls. Upstream reported JSON truncation was not reproduced here; existing whole-item output_limit semantics remain.

### 2026-11-14 — Async discovery guidance follow-up (pi #10555)
- Mark searchTools, describeTool and describeNamespace with await in default codemodetool discovery guidance; ALL_TOOLS remains synchronous and custom host descriptions are unchanged. No API/scheduling/ranking change. Independent sandbox control confirms JSON.stringify of unawaited discovery Promise yields '{}' and awaited calls return names; this is not evidence of live model failure rates or token savings.
- Full affected agent/codemodetool race16.536s and vet exit0; new default/custom wording regression passed. Independent static review no blockers. Separate audit overlay including prototype serialization controls race x3 6.066s. Appended to297 only after checking expected remote head9e7e7f; no remote merge/live calls.
## 2026-11-14: Bound Codex CLI callback connection cleanup

- Related pi #11311: the Go MCP layer does not own a callback listener; a separate CLI Codex localhost probe proved an accepted spare TCP socket survived the existing two-second Shutdown deadline (RED 2.138s). Keep that graceful budget; call server.Close only if Shutdown returns an error. No token/auth/retry or MCP-host behavior changes.
- Regression covers complete success/error HTML, spare preconnection, accepted incomplete headers, canceled WaitForCode, repeated Close, and active response delivery before graceful shutdown completes. Closing sockets is not forcible termination of arbitrary handler goroutines or hijacked connections.
- Final-runtime full internal/cli race PASS 5.349s and vet exit0; final strengthened test-only target race×3 PASS 13.289s and vet exit0. Independent target race×3 PASS 11.324s; independent static review and parent review found no blockers. Initial author target 13.339s preceded final test refinements. Only localhost synthetic state/code; no live sign-in, paid service, CI dispatch or deployment.

## 2026-11-15 - Prepare and publish v0.23.2

- Updated the primary workspace to remote master, including PRs #228-262 and
  the reviewed #263-298 integration merged through #299. Prepared the release
  on codex/release-v0.23.2; the pre-existing superagent/README.md edit remains
  unchanged and excluded from the release commit.
- Bumped package and examples versions to 0.23.2 and added release notes covering
  provider/runtime fixes and explicit opt-ins. Called out the default provider
  redirect restriction, OAuth redirect rejection and stricter malformed-response
  handling. No third-party dependency was added or updated.
- Windows Go 1.26.4: root and examples go list -mod=readonly -m all passed with
  GOWORK=off; version references, release-note links and diff hygiene passed.
  No release-time full/race suite, UI acceptance, live-provider call, manual CI,
  binary/package build, deployment or downstream update was performed.
- Delivery targets master and an annotated v0.23.2 source tag atomically, followed
  by a GitHub Release without uploaded assets. Publication verification checks
  remote branch/tag identity, release metadata and Go module resolution.

## 2026-11-20 — Preserve required reasoning summaries in OpenAI Responses continuations

- Preserve a supplied empty summary array when capturing reasoning from incremental or terminal Responses events. The shared Responses replay writer supplies an empty array for older reasoning signatures that omitted the field. Existing nonempty summaries, encrypted content and function items retain their values.
- Reproduced the loss with incremental and terminal-only fixtures and replayed older history through the OpenAI and Codex writers. The pkg/pigo package tests and vet passed, along with focused replay tests under the race detector. Local source change only.

- Release preparation for v0.23.3 updates the package version, example module and source release notes so ai-relay can consume the fix by tag.

## 2026-12-09 — Gemini and superagent review fixes

- Gemini Interactions requires a protocol terminal event, stops reading on completion, preserves exact function arguments, and decodes object-valued hosted tool deltas. Disabling parallel tool calls returns an error before transport.
- Gemini Decisions respects tool choice and router system instructions, includes tool evidence in classification input, validates returned answer types and values, and retains reported usage on blocked or invalid classifications.
- Task assessment budgets the serialized DecisionPrompt including Questions. Both assessment adapters reject missing workload for actions that require classification. DecisionModel shares cancellation and error handling with the stream-based assessor and preserves explicit DeepSeek thinking off. NewRouter uses both action and task_id for strict structured output, with an empty ID for new and ignore.
- Google hosted tools are declared on individual models. GenerateContent records executable code and corresponding results across chunks, matching the optional execution ID. Latest aliases inherit catalog estimates and use the reported modelVersion for usage when a matching catalog entry is available. Explicit caller price overrides take precedence.
- For the documented Flash price transition, the catalog selects rates at load time and GenerateContent usage uses the request start date with a UTC cutoff on 2027-01-01. The December standard rates per million input, output and cached input tokens are USD 0.75, 3.75 and 0.075. [Gemini 3.8 Flash pricing](https://aistudio.google.com/docs/models/gemini-3.8-flash#pricing)
- Verified on Windows with Go 1.26.4. The root module passed `go test -count=1 ./...`. The Google and decision regressions passed under the race detector, and `go vet ./pkg/pigo ./superagent` passed. Provider fixtures ran locally. Live provider behavior was outside this validation.

- Prepared v0.24.0 as a minor release for the new Gemini provider APIs and the
  superagent DecisionModel interface. Updated the package version and the
  example module dependency. [Release notes](releases/v0.24.0.md)

## 2026-12-13 Shared read-only analysis scheduling

- Added superagent.AnalysisPool for rolling per-plan concurrency under a shared budget. The host can use the in-memory default or bind an AnalysisQueue to its own authorized, durable plan. The ordered report preserves failed positions and marks UTF-8 truncation. Cancellation waits for callbacks to exit. The existing worker, journal and delivery protocols are unchanged.
- Added an offline example, host contract and deterministic tests for refill, shared capacity, cancellation, restore, failed items, queue integrity and result bounds.
- Windows validation passed with Go 1.26.4, go test and go vet for ./superagent/..., plus five focused race runs. A temporary consumer workspace and Go source overlay with Go 1.26.11 exercised the new pool through the existing analysis tests and nine isolated PostgreSQL 16 cases, including interrupted execution, ownership transfer and one final delivery. No permanent consumer dependency change, provider call or release.

## 2026-12-14 Foreground tool selection, handoffs and execution feedback

- Added opt-in SuperAgent helpers for atomic tool bundles, strict workspace handoffs, one draft correction, and receipt-based completion with steering preserved. Validation uses the existing JSON object checker before normalization. Tool and worker observers expose bounded, content-free summaries.
- Limited analysis queue claims to the number of planned positions so completed work no longer waits for an extra slot. Added deterministic coverage for shared capacity and duplicate claims. Hosts still supply permissions, execution, storage and delivery.
- Windows validation passed for go test and go vet on ./superagent/..., focused race tests and local integration with a consumer. No new dependencies, live provider requests, release tag or deployment.

## 2026-12-14 SuperAgent integration review

- Reproduced lost correction instructions in the provider transcript, tool overrides surviving into a restricted turn and a review consuming the final time reserve. Applied corrections to the temporary model input while preserving provider selection and persistent history.
- Closed receipt shortcuts on unclassified calls, isolated failed steering polls, counted the complete tool declaration and rejected null handoff labels. Parsed-only arguments no longer produce false repeat counts.
- Added AnalysisPlan.Settled for restored queues to skip unnecessary waits for shared slots. All positions still require validated terminal results.
- Windows checks passed for SuperAgent packages, agent and strictschema tests, focused race tests, SuperAgent vet and local consumer integration. No live model requests or deployment.

## 2026-12-14 Release v0.25.0

- Prepared the SuperAgent additions as a minor release. Updated the package version, example dependency and [release notes](releases/v0.25.0.md).
- Checked version consistency, formatting and the release diff. Reused the preceding review results. No new test runs or uploaded packages.

## 2026-12-19 Zero-token routine wake gate and release v0.26.0

- Added opt-in `superagent.RoutineGate` (`NewRoutineGate`, `Run`) and coordinator helpers (`SuperAgent.CheckRoutineTarget`, `SuperAgent.RunRoutine`) for zero-token deterministic probes, non-blocking overlap prevention, labeled untrusted wake envelopes, and atomic target readiness checks (active work, pending controls, legacy/thread subscriptions and review holds) without changing journal formats or recovery rules.
- Review remediation scoped legacy subscription checks to `!a.main.chatRouting`, ordered coordinator readiness checks ahead of host `CheckTarget`, matched `submitLocked` reply-echo/duplicate precedence, omitted blank text in structured envelopes, and added legacy `Open`, closed-coordinator and canceled-context regressions.
- Verified with `gofmt`, `go vet ./superagent/...`, `go test -race -timeout 30s -v ./superagent -run Routine` (7/7 pass, 1.191s) and full `go test -timeout 120s ./superagent` (26.450s) with `GOWORK=off`.
- Prepared the minor release `v0.26.0`: updated `pkg/pigo/version.go`, `examples/go.mod`, and [release notes](releases/v0.26.0.md).

## 2026-12-19 SuperAgent SSE streaming, reverse MCP server, and release v0.27.0

- Added `superagent.ServeSSE` and `superagent.ServeTaskProgressSSE` (`superagent/sse.go`) for standard single-channel HTTP Server-Sent Events with serialized heartbeat keepalives, strict single-line ID/event validation, explicit payload bounds, and pre-header task subscription validation.
- Added opt-in `superagent/mcpserver` (`superagent/mcpserver/server.go`) built on the pinned official `github.com/modelcontextprotocol/go-sdk v1.8.0`, exposing read-only `superagent_status` and `superagent_reports` by default, opt-in `superagent_submit` with fixed host `Source`, and per-call `Authorize` checks without exposing private Worker transcripts or credentials.
- Verified with `gofmt`, `go vet ./superagent/...`, `-race` tests on `superagent` SSE and `superagent/mcpserver`, and full `./superagent/...` test suite with `GOWORK=off`.
- Prepared minor release `v0.27.0`: updated `pkg/pigo/version.go`, `examples/go.mod`, and [release notes](releases/v0.27.0.md).

## 2026-12-23 Adopt MITNC-1.0 for pi-go

- Updated the root license and README badge and terms using the [MITNC-1.0 template](https://github.com/the-shop/mitnc/blob/main/LICENSE). Preserved the full Pi AI MIT notice in the root license and left the QuickJS notices unchanged.
- Compared the project terms with the template after substituting the copyright holder. Verified the Pi AI notice against the local upstream license, checked the README links and ran `git diff --check`. No Go code changed.

## 2026-12-25 Standardize agent Usage, model step telemetry, and release v0.28.0

- Added `agent.Usage` (`Message.Usage`) and credential-free `agent.ModelStepUsage` (`AgentEvent.StepUsage`, `AgentTurnContext.StepUsage`) in `agent/types.go`, propagated `pigo.AssistantMessage.Usage` (including cache read/write tokens) in `agent/pigo_stream_model.go`, and wired step timing, cloning, and `RunID` stamping across `agent/engine.go`, `agent/turn_hooks.go`, and `agent/runner.go`.
- Added unit tests in `agent/usage_test.go` covering reported/unreported/negative usage, multi-step telemetry, clone isolation, and credential exclusion.
- Verified with `go test -race ./agent/... ./superagent/...` and `go vet ./agent/... ./superagent/...`.
- Prepared minor release `v0.28.0`: updated `pkg/pigo/version.go`, `examples/go.mod`, and [release notes](releases/v0.28.0.md).

## 2026-12-25 Dynamic top-level checkpoint tools, receipts, waiting_approval, and release v0.29.0

- Added `agent.Runner.ResumePendingToolCallsWithReceipts` (`agent/receipts.go`, `agent/runner.go`, `agent/engine.go`).
- Added opt-in `checkpoint.RunnerConfig.AllowDynamicTools` and `MaxReceipts` (`agent/checkpoint/types.go`, `codec.go`, `runner.go`), rejecting dynamically resolved container/child tools, pinning each suspended tool's canonical `ToolDeclaration` SHA-256 digest across restarts, persisting `ToolReceipt` records, and guarding resume failures after tool entry into `StatusIndeterminate`.
- Added `"waiting_approval"` as a first-class worker outcome/report/task status in `superagent` (`types.go`, `superagent.go`, `progress.go`, `watchdog.go`, `execution_metrics.go`).
- Added regressions in `agent/checkpoint/dynamic_tools_test.go` and `superagent/approval_status_test.go`; verified with `go test -race ./agent ./agent/checkpoint ./superagent` and `go vet ./agent/... ./superagent/...`.
- Prepared minor release `v0.29.0`: updated `pkg/pigo/version.go`, `examples/go.mod`, and [release notes](releases/v0.29.0.md).

## 2026-12-25 Pre-dispatch steering, loop/budget guards, TurnContext freeze, ExecutionEvent, and release v0.30.0

- Added opt-in `AgentDefinition.SteerBeforeToolDispatch`, `RunLimits` (`ErrRunBudgetExceeded`), `LoopGuard` (`ErrRepeatedToolCallLoop`), and `ToolResolver`-preserving `SystemPrompt`/`Messages` updates on `AgentLoopTurnUpdate` (`agent/types.go`, `errors.go`, `definition.go`, `options.go`, `engine.go`, `harness_guards_test.go`).
- Added frozen per-turn dynamic context storage and prefix-stable replay in `agent/session/turn_context.go` (`AppendTurnContext`, `TurnContexts`, `ContextWithTurnContexts`, `turn_context_test.go`) on top of standard v2 JSONL logs.
- Added trusted-host `superagent.ExecutionEvent` and `Job.ObserveExecution` (`superagent/types.go`, `pi_adapter.go`, `execution_event_test.go`) exposing payload-free `turn_start`/`model_step`/`tool_start`/`tool_end`/`turn_end` telemetry with `ModelStepUsage`.
- Verified with `-race` tests across `./agent`, `./agent/checkpoint`, `./agent/turnloop`, `./agent/session`, and `./superagent`, plus `go vet ./agent/... ./superagent/...`.
- Prepared minor release `v0.30.0`: updated `pkg/pigo/version.go`, `examples/go.mod`, and [release notes](releases/v0.30.0.md).


## 2026-12-25 Audit fixes for pre-dispatch steering, steered metrics, checkpoint receipt tokens, and release v0.30.1

- Preserved already-dequeued pre-dispatch steering messages on early returns (`recordJournal` error, `FinishTurn` error, `TurnActionEnd`) in `agent/engine.go`.
- Added engine-owned `AgentEvent.Provenance` (`agent/types.go`, `agent/engine.go`) preserving `ToolResult` positional compatibility; updated `superagent/pi_adapter.go` and `superagent/execution_metrics.go` so `skipped_by_steering` tool events do not poison worker status (`completed_with_tool_errors` / `NeedsReview`) or `ToolCallObserver` attempt metrics.
- Rebased `ToolReceipt.Token` and non-zero `ParentToken` in `agent/checkpoint/runner.go` (`appendReceipts`) across `Run` + `Resume` and enforced unique non-zero receipt tokens with `ParentToken < Token` in `agent/checkpoint/codec.go`.
- Verified with `go test -race -count=1 ./agent ./agent/checkpoint ./agent/session ./superagent` and `go vet ./agent/... ./superagent/...`.
- Prepared patch release `v0.30.1`: updated `pkg/pigo/version.go`, `examples/go.mod`, and [release notes](releases/v0.30.1.md).
