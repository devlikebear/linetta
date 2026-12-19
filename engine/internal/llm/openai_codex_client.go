package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/devlikebear/linetta/engine/internal/llm/internal/auth"
)

const (
	openAICodexProviderLabel = "openai-codex"
	codexResponsesBetaHeader = "responses=experimental"
	// codexOriginatorHeader names the client to the ChatGPT backend. It still
	// says "tars": the backend sees this value, and whether it accepts another
	// name has not been checked with a live call.
	codexOriginatorHeader = "tars"
)

type codexCredentialResolver func() (auth.CodexCredential, error)
type codexCredentialRefresher func(ctx context.Context, cred auth.CodexCredential) (auth.CodexCredential, error)

type openAICodexToolNameMap struct {
	outboundByOriginal map[string]string
	originalByOutbound map[string]string
}

// OpenAICodexClient talks to the OpenAI Responses API used by ChatGPT's
// Codex backend, which authenticates by OAuth rather than an API key.
type OpenAICodexClient struct {
	baseURL       string
	model         string
	authMode      string
	oauthProvider string
	apiKey        string
	authConfig    auth.ProviderAuthConfig
	config        ClientConfig
	httpClient    *http.Client

	resolveCredential codexCredentialResolver
	refreshCredential codexCredentialRefresher

	mu                sync.RWMutex
	overrideCred      *auth.CodexCredential
	lastRateLimit     *CodexRateLimitSnapshot
	rateLimitObserver func(CodexRateLimitSnapshot)
	validatedOnStart  bool
}

// NewOpenAICodexClient builds a Codex client from a resolved OAuth credential.
func NewOpenAICodexClient(baseURL, model, authMode, oauthProvider, apiKey string) (*OpenAICodexClient, error) {
	return newOpenAICodexClientWithAuthConfig(
		baseURL,
		model,
		auth.ProviderAuthConfig{
			Provider:      openAICodexProviderLabel,
			AuthMode:      authMode,
			OAuthProvider: oauthProvider,
			APIKey:        apiKey,
		},
		DefaultClientConfig(),
		nil,
		nil,
	)
}

func newOpenAICodexClientWithAuthConfig(
	baseURL, model string,
	authConfig auth.ProviderAuthConfig,
	config ClientConfig,
	resolver codexCredentialResolver,
	refresher codexCredentialRefresher,
) (*OpenAICodexClient, error) {
	authConfig = normalizeOpenAICodexAuthConfig(authConfig)
	client, err := newOpenAICodexClientWithConfig(
		baseURL,
		model,
		authConfig.AuthMode,
		authConfig.OAuthProvider,
		authConfig.APIKey,
		config,
		resolver,
		refresher,
	)
	if err != nil {
		return nil, err
	}
	client.authConfig = authConfig
	return client, nil
}

func newOpenAICodexClientWithConfig(
	baseURL, model, authMode, oauthProvider, apiKey string,
	config ClientConfig,
	resolver codexCredentialResolver,
	refresher codexCredentialRefresher,
) (*OpenAICodexClient, error) {
	if _, err := requireConfiguredValue(openAICodexProviderLabel, "base url", baseURL); err != nil {
		return nil, err
	}
	if _, err := requireConfiguredValue(openAICodexProviderLabel, "model", model); err != nil {
		return nil, err
	}

	mode := strings.TrimSpace(strings.ToLower(authMode))
	if mode == "" {
		mode = "oauth"
	}
	if err := ValidateProviderAuthMode("openai-codex", mode); err != nil {
		return nil, err
	}

	client := &OpenAICodexClient{
		baseURL:       strings.TrimRight(baseURL, "/"),
		model:         strings.TrimSpace(model),
		authMode:      mode,
		oauthProvider: strings.TrimSpace(strings.ToLower(oauthProvider)),
		apiKey:        strings.TrimSpace(apiKey),
		authConfig: normalizeOpenAICodexAuthConfig(auth.ProviderAuthConfig{
			Provider:      openAICodexProviderLabel,
			AuthMode:      mode,
			OAuthProvider: strings.TrimSpace(strings.ToLower(oauthProvider)),
			APIKey:        strings.TrimSpace(apiKey),
		}),
		config:            config,
		httpClient:        newHTTPClient(config.HTTPTimeout),
		resolveCredential: resolver,
		refreshCredential: refresher,
	}
	if client.resolveCredential == nil {
		client.resolveCredential = client.defaultResolveCredential
	}
	if client.refreshCredential == nil {
		client.refreshCredential = client.defaultRefreshCredential
	}

	cred, err := client.getCredential()
	if err != nil {
		return nil, err
	}
	client.setOverrideCredential(cred)
	client.validatedOnStart = true
	return client, nil
}

func (c *OpenAICodexClient) Ask(ctx context.Context, prompt string) (string, error) {
	return askFromSinglePrompt(ctx, c.Chat, prompt)
}

func (c *OpenAICodexClient) Chat(ctx context.Context, messages []ChatMessage, opts ChatOptions) (ChatResponse, error) {
	cred, err := c.getCredential()
	if err != nil {
		return ChatResponse{}, newProviderError(openAICodexProviderLabel, "auth", err)
	}
	// Codex is stream-only. The ChatGPT backend answers a non-streaming
	// request with 400 "Stream must be set to true", so the old shape --
	// try JSON first, fall back to SSE on that error -- cost every Ask() and
	// every OnDelta-less Chat() a wasted round trip before it could start.
	// The SSE parser already assembles a full ChatResponse when there is no
	// OnDelta, so callers see no difference.
	return c.chatWithCredential(ctx, cred, messages, opts, true, true)
}

func (c *OpenAICodexClient) chatWithCredential(
	ctx context.Context,
	cred auth.CodexCredential,
	messages []ChatMessage,
	opts ChatOptions,
	allowRefreshRetry bool,
	allowTransientRetry bool,
) (ChatResponse, error) {
	const streaming = true
	toolNameMap := newOpenAICodexToolNameMap(opts.Tools)
	body, err := buildOpenAICodexRequestBody(messages, opts, c.model, streaming, toolNameMap, c.config)
	if err != nil {
		return ChatResponse{}, newProviderError(openAICodexProviderLabel, "parse", err)
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return ChatResponse{}, newProviderError(openAICodexProviderLabel, "parse", fmt.Errorf("marshal request: %w", err))
	}
	logLLMRequestPayload(openAICodexProviderLabel, rawBody)

	resp, cred, refreshed, err := c.postResponses(ctx, cred, rawBody, allowRefreshRetry)
	if err != nil {
		return ChatResponse{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := checkHTTPStatus(resp, openAICodexProviderLabel); err != nil {
		return ChatResponse{}, err
	}

	parsedResp, err := parseOpenAICodexSSE(resp.Body, opts, toolNameMap)
	if err != nil {
		if allowTransientRetry && isOpenAICodexRetryableStreamError(err) {
			return c.chatWithCredential(ctx, cred, messages, opts, allowRefreshRetry && !refreshed, false)
		}
		return ChatResponse{}, err
	}
	return parsedResp, nil
}

// postResponses sends one streaming request body to /codex/responses. When
// the backend answers 401/403 and an OAuth refresh token is at hand, it
// refreshes the credential once and sends the body again; the returned
// credential is the one the response was made with, and refreshed says
// whether that happened. The caller closes the response body.
func (c *OpenAICodexClient) postResponses(
	ctx context.Context,
	cred auth.CodexCredential,
	rawBody []byte,
	allowRefreshRetry bool,
) (resp *http.Response, used auth.CodexCredential, refreshed bool, err error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		resolveOpenAICodexResponsesURL(c.baseURL),
		bytes.NewReader(rawBody),
	)
	if err != nil {
		return nil, cred, false, newProviderError(openAICodexProviderLabel, "request", fmt.Errorf("create request: %w", err))
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("OpenAI-Beta", codexResponsesBetaHeader)
	req.Header.Set("originator", codexOriginatorHeader)
	if strings.TrimSpace(cred.AccountID) != "" {
		req.Header.Set("chatgpt-account-id", strings.TrimSpace(cred.AccountID))
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err = doRawPreparedRequest(req, openAICodexProviderLabel, transportHTTPClient(c.httpClient, true))
	if err != nil {
		return nil, cred, false, err
	}
	if snap := parseCodexRateLimitHeaders(resp.Header); snap != nil {
		c.setLastRateLimit(snap)
	}

	if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) &&
		allowRefreshRetry &&
		c.authMode == "oauth" &&
		strings.TrimSpace(cred.RefreshToken) != "" {
		_ = resp.Body.Close()
		next, refreshErr := c.refreshCredential(ctx, cred)
		if refreshErr != nil {
			return nil, cred, false, newProviderError(openAICodexProviderLabel, "auth", refreshErr)
		}
		if strings.TrimSpace(next.AccountID) == "" {
			next.AccountID = auth.ParseCodexAccountIDFromJWT(next.AccessToken)
		}
		c.setOverrideCredential(next)
		resp, next, _, err = c.postResponses(ctx, next, rawBody, false)
		return resp, next, true, err
	}
	return resp, cred, false, nil
}

func isOpenAICodexRetryableStreamError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.TrimSpace(strings.ToLower(err.Error()))
	if message == "" {
		return false
	}
	return strings.Contains(message, "internal_error") ||
		strings.Contains(message, "stream error: stream id") ||
		strings.Contains(message, "received from peer")
}

func (c *OpenAICodexClient) getCredential() (auth.CodexCredential, error) {
	c.mu.RLock()
	if c.overrideCred != nil {
		cred := *c.overrideCred
		c.mu.RUnlock()
		return cred, nil
	}
	c.mu.RUnlock()

	cred, err := c.resolveCredential()
	if err != nil {
		return auth.CodexCredential{}, err
	}
	if strings.TrimSpace(cred.AccountID) == "" {
		cred.AccountID = auth.ParseCodexAccountIDFromJWT(cred.AccessToken)
	}
	return cred, nil
}

func (c *OpenAICodexClient) setOverrideCredential(cred auth.CodexCredential) {
	c.mu.Lock()
	defer c.mu.Unlock()
	copy := cred
	c.overrideCred = &copy
}

// LastCodexRateLimit returns the most recent rate-limit snapshot observed
// from `/codex/responses` response headers, if any. Implements
// CodexRateLimitSource.
func (c *OpenAICodexClient) LastCodexRateLimit() (CodexRateLimitSnapshot, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.lastRateLimit == nil {
		return CodexRateLimitSnapshot{}, false
	}
	return *c.lastRateLimit, true
}

func (c *OpenAICodexClient) setLastRateLimit(snap *CodexRateLimitSnapshot) {
	if snap == nil {
		return
	}
	c.mu.Lock()
	copy := *snap
	c.lastRateLimit = &copy
	observer := c.rateLimitObserver
	c.mu.Unlock()
	if observer != nil {
		observer(copy)
	}
}

// SetRateLimitObserver registers a callback invoked once per parsed
// `x-codex-*` snapshot. Wired by the server at startup so that an external
// watcher (e.g. SSE notification dispatcher) can react to threshold
// crossings without the client having to know about server concerns.
// Passing nil clears the observer.
func (c *OpenAICodexClient) SetRateLimitObserver(fn func(CodexRateLimitSnapshot)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rateLimitObserver = fn
}

func (c *OpenAICodexClient) defaultResolveCredential() (auth.CodexCredential, error) {
	return auth.ResolveProviderCredential(c.authConfig)
}

func (c *OpenAICodexClient) defaultRefreshCredential(ctx context.Context, cred auth.CodexCredential) (auth.CodexCredential, error) {
	return auth.RefreshProviderCredential(ctx, c.authConfig, cred, auth.ProviderRefreshOptions{PersistSource: true})
}

func resolveOpenAICodexResponsesURL(baseURL string) string {
	normalized := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(normalized, "/codex/responses") {
		return normalized
	}
	if strings.HasSuffix(normalized, "/codex") {
		return normalized + "/responses"
	}
	return normalized + "/codex/responses"
}

func normalizeOpenAICodexAuthConfig(config auth.ProviderAuthConfig) auth.ProviderAuthConfig {
	if strings.TrimSpace(config.Provider) == "" {
		config.Provider = openAICodexProviderLabel
	}
	config.Provider = strings.TrimSpace(strings.ToLower(config.Provider))
	config.AuthMode = strings.TrimSpace(strings.ToLower(config.AuthMode))
	config.OAuthProvider = strings.TrimSpace(strings.ToLower(config.OAuthProvider))
	config.APIKey = strings.TrimSpace(config.APIKey)
	config.CodexHome = strings.TrimSpace(config.CodexHome)
	if config.AuthMode == "" {
		config.AuthMode = "oauth"
	}
	if config.OAuthProvider == "" {
		config.OAuthProvider = openAICodexProviderLabel
	}
	return config
}

func buildOpenAICodexRequestBody(messages []ChatMessage, opts ChatOptions, model string, stream bool, nameMap openAICodexToolNameMap, config ClientConfig) (map[string]any, error) {
	if containsPDFDocumentBlock(messages) {
		return nil, newPDFUnsupportedError(openAICodexProviderLabel)
	}
	instructions := make([]string, 0, len(messages))
	input := make([]any, 0, len(messages))
	callSeq := 0

	for _, msg := range messages {
		role := strings.ToLower(strings.TrimSpace(msg.Role))
		switch role {
		case "system":
			if s := strings.TrimSpace(msg.Content); s != "" {
				instructions = append(instructions, s)
			}
		case "user":
			content := toCodexUserContent(msg)
			input = append(input, map[string]any{
				"role":    "user",
				"content": content,
			})
		case "assistant":
			if strings.TrimSpace(msg.Content) != "" {
				input = append(input, map[string]any{
					"type":   "message",
					"role":   "assistant",
					"status": "completed",
					"content": []any{
						map[string]any{"type": "output_text", "text": msg.Content},
					},
				})
			}
			for _, tc := range msg.ToolCalls {
				name := nameMap.outbound(tc.Name)
				if name == "" {
					continue
				}
				callID := strings.TrimSpace(tc.ID)
				if callID == "" {
					callSeq++
					callID = fmt.Sprintf("call_%d", callSeq)
				}
				args := strings.TrimSpace(tc.Arguments)
				if args == "" {
					args = "{}"
				}
				input = append(input, map[string]any{
					"type":      "function_call",
					"call_id":   callID,
					"name":      name,
					"arguments": args,
				})
			}
		case "tool":
			callID := strings.TrimSpace(msg.ToolCallID)
			if callID == "" {
				continue
			}
			output := msg.Content
			if strings.TrimSpace(output) == "" {
				output = "(no output)"
			}
			input = append(input, map[string]any{
				"type":    "function_call_output",
				"call_id": callID,
				"output":  output,
			})
		}
	}

	if needsCodexJSONHint(messages, opts.ResponseFormat) {
		input = append(input, map[string]any{
			"role":    "user",
			"content": toCodexUserContent(ChatMessage{Role: "user", Content: codexJSONObjectHint}),
		})
	}

	body := map[string]any{
		"model":   strings.TrimSpace(model),
		"store":   false,
		"stream":  stream,
		"input":   input,
		"include": []string{"reasoning.encrypted_content"},
	}
	if len(instructions) > 0 {
		body["instructions"] = strings.Join(instructions, "\n\n")
	}
	// The Codex CLI sends its session id here on the same backend; a stable
	// key per chat session keeps its turns on one prompt cache.
	if key := promptCacheKey(opts.CacheKey); key != "" {
		body["prompt_cache_key"] = key
	}

	if len(opts.Tools) > 0 {
		tools, err := convertOpenAICodexTools(opts.Tools, nameMap)
		if err != nil {
			return nil, err
		}
		body["tools"] = tools
		choice := opts.ToolChoice
		if choice == nil {
			choice = ToolChoiceAuto()
		}
		if tc := toOpenAICompatibleToolChoice(choice, openAICodexProviderLabel, opts.Tools); tc != nil {
			body["tool_choice"] = tc
		}
		body["parallel_tool_calls"] = true
	}
	if textFormat := toCodexTextFormat(opts.ResponseFormat); textFormat != nil {
		body["text"] = map[string]any{"format": textFormat}
	}
	// RF-049: route ReasoningEffort and ServiceTier to the Responses API.
	// reasoning.effort uses the same vocabulary as openai_compat
	// (none/minimal/low/medium/high). service_tier is passed through
	// directly when configured; an explicit "none"/"" disables it.
	if effort := effectiveReasoningEffort(config, opts); effort != "" && effort != "none" {
		body["reasoning"] = map[string]any{"effort": effort}
	}
	if tier := effectiveServiceTier(config, opts); tier != "" {
		body["service_tier"] = tier
	}
	return body, nil
}

// codexJSONObjectHint is appended to the input when a json_object response
// is requested and no input message says "json".
const codexJSONObjectHint = "Respond with a JSON object."

// needsCodexJSONHint reports whether a json_object request would be refused:
// the Responses API answers 400 unless an input message contains the word
// "json", and system messages do not count because they are sent as
// instructions. Callers that put the format only in their system prompt (the
// goal judge, the critic) failed on this provider alone.
func needsCodexJSONHint(messages []ChatMessage, rf *ResponseFormat) bool {
	if rf == nil || rf.Type != ResponseFormatJSONObject {
		return false
	}
	for _, msg := range messages {
		if strings.EqualFold(strings.TrimSpace(msg.Role), "system") {
			continue
		}
		if strings.Contains(strings.ToLower(msg.Content), "json") {
			return false
		}
	}
	return true
}

// toCodexTextFormat converts ResponseFormat to the Responses API text.format
// envelope, which differs from Chat Completions' response_format. The
// json_schema variant carries name/schema/strict at the top level (no
// nested "json_schema" wrapper).
func toCodexTextFormat(rf *ResponseFormat) map[string]any {
	if rf == nil {
		return nil
	}
	switch rf.Type {
	case ResponseFormatText:
		return map[string]any{"type": "text"}
	case ResponseFormatJSONObject:
		return map[string]any{"type": "json_object"}
	case ResponseFormatJSONSchema:
		if len(rf.Schema) == 0 {
			return nil
		}
		out := map[string]any{
			"type":   "json_schema",
			"name":   strings.TrimSpace(rf.Name),
			"schema": json.RawMessage(rf.Schema),
		}
		if out["name"] == "" {
			out["name"] = "response"
		}
		if rf.Strict {
			out["strict"] = true
		}
		return out
	}
	return nil
}

func convertOpenAICodexTools(tools []ToolSchema, nameMap openAICodexToolNameMap) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		name := nameMap.outbound(tool.Function.Name)
		if name == "" {
			continue
		}
		item := map[string]any{
			"type":        "function",
			"name":        name,
			"description": strings.TrimSpace(tool.Function.Description),
		}
		if len(tool.Function.Parameters) > 0 {
			var params any
			if err := json.Unmarshal(tool.Function.Parameters, &params); err != nil {
				return nil, fmt.Errorf("decode tool parameters for %s: %w", name, err)
			}
			item["parameters"] = params
		}
		out = append(out, item)
	}
	return out, nil
}

func parseOpenAICodexSSE(body io.Reader, opts ChatOptions, nameMap openAICodexToolNameMap) (ChatResponse, error) {
	var (
		builder          strings.Builder
		reasoningBuilder strings.Builder
		usage            Usage
		stopReason       string
		hasTextDelta     bool
		toolCallsByID    = map[string]ToolCall{}
		toolOrder        []string
	)

	scanner := createSSEScanner(body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		if payload == "[DONE]" {
			break
		}
		logLLMStreamPayload(openAICodexProviderLabel, payload)

		var event map[string]any
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			return ChatResponse{}, newProviderError(openAICodexProviderLabel, "parse", fmt.Errorf("decode stream event: %w", err))
		}
		eventType := strings.TrimSpace(getStringAny(event["type"]))
		switch eventType {
		case "response.output_text.delta":
			delta := getStringAny(event["delta"])
			if delta == "" {
				continue
			}
			hasTextDelta = true
			builder.WriteString(delta)
			if opts.OnDelta != nil {
				opts.OnDelta(delta)
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			delta := getStringAny(event["delta"])
			if delta == "" {
				continue
			}
			reasoningBuilder.WriteString(delta)
			if opts.OnReasoningDelta != nil {
				opts.OnReasoningDelta(delta)
			}
		case "response.output_item.added":
			item := castMapAny(event["item"])
			parseOpenAICodexToolCallFromItem(item, toolCallsByID, &toolOrder, nameMap)
			if opts.OnToolCallStart != nil && strings.TrimSpace(getStringAny(item["type"])) == "function_call" {
				if name := strings.TrimSpace(getStringAny(item["name"])); name != "" {
					opts.OnToolCallStart(nameMap.original(name))
				}
			}
		case "response.content_part.added":
		// no-op in v1: content_part lifecycle only
		case "response.output_item.done":
			item := castMapAny(event["item"])
			parseOpenAICodexToolCallFromItem(item, toolCallsByID, &toolOrder, nameMap)
			if !hasTextDelta {
				text := extractOpenAICodexOutputText(item)
				if text != "" {
					hasTextDelta = true
					builder.WriteString(text)
					if opts.OnDelta != nil {
						opts.OnDelta(text)
					}
				}
			}
		case "response.completed", "response.done":
			response := castMapAny(event["response"])
			usage = parseOpenAICodexUsage(castMapAny(response["usage"]))
			if status := strings.TrimSpace(getStringAny(response["status"])); status != "" {
				stopReason = status
			}
		case "response.failed", "error":
			return ChatResponse{}, newProviderError(openAICodexProviderLabel, "request", fmt.Errorf("%s", extractOpenAICodexErrorMessage(event)))
		}
	}
	if err := scanner.Err(); err != nil {
		return ChatResponse{}, newProviderError(openAICodexProviderLabel, "stream", fmt.Errorf("read stream response: %w", err))
	}

	toolCalls := orderedOpenAICodexToolCalls(toolCallsByID, toolOrder)
	if strings.TrimSpace(stopReason) == "" {
		if len(toolCalls) > 0 {
			stopReason = "tool_calls"
		} else {
			stopReason = "stop"
		}
	}
	return ChatResponse{
		Message: ChatMessage{
			Role:             "assistant",
			Content:          builder.String(),
			ToolCalls:        toolCalls,
			ReasoningContent: reasoningBuilder.String(),
		},
		Usage:      usage,
		StopReason: stopReason,
	}, nil
}

func parseOpenAICodexUsage(raw map[string]any) Usage {
	cached := getIntAny(raw["cached_tokens"])
	if cached <= 0 {
		cached = getIntAny(raw["input_cached_tokens"])
	}
	cacheRead := getIntAny(raw["cache_read_tokens"])
	cacheWrite := getIntAny(raw["cache_write_tokens"])
	if details := castMapAny(raw["input_tokens_details"]); len(details) > 0 {
		if cached <= 0 {
			cached = getIntAny(details["cached_tokens"])
		}
		if cacheRead <= 0 {
			cacheRead = getIntAny(details["cache_read_tokens"])
		}
		if cacheWrite <= 0 {
			cacheWrite = getIntAny(details["cache_write_tokens"])
		}
	}
	return Usage{
		InputTokens:      getIntAny(raw["input_tokens"]),
		OutputTokens:     getIntAny(raw["output_tokens"]),
		CachedTokens:     cached,
		CacheReadTokens:  cacheRead,
		CacheWriteTokens: cacheWrite,
	}
}

func parseOpenAICodexToolCallFromItem(item map[string]any, calls map[string]ToolCall, order *[]string, nameMap openAICodexToolNameMap) {
	if strings.TrimSpace(getStringAny(item["type"])) != "function_call" {
		return
	}
	callID := strings.TrimSpace(firstNonEmptyAny(item["call_id"], item["id"]))
	if callID == "" {
		return
	}
	existing, ok := calls[callID]
	if !ok {
		existing = ToolCall{ID: callID}
		*order = append(*order, callID)
	}
	if name := strings.TrimSpace(getStringAny(item["name"])); name != "" {
		name = nameMap.original(name)
		existing.Name = name
	}
	if args := getStringAny(item["arguments"]); args != "" {
		existing.Arguments = args
	}
	calls[callID] = existing
}

func newOpenAICodexToolNameMap(tools []ToolSchema) openAICodexToolNameMap {
	m := openAICodexToolNameMap{
		outboundByOriginal: map[string]string{},
		originalByOutbound: map[string]string{},
	}
	for _, schema := range tools {
		original := strings.TrimSpace(schema.Function.Name)
		if original == "" {
			continue
		}
		if _, exists := m.outboundByOriginal[original]; exists {
			continue
		}
		base := sanitizeOpenAICodexToolName(original)
		if base == "" {
			continue
		}
		candidate := base
		if prev, exists := m.originalByOutbound[candidate]; exists && prev != original {
			for idx := 2; ; idx++ {
				candidate = fmt.Sprintf("%s_%d", base, idx)
				if prev2, exists2 := m.originalByOutbound[candidate]; !exists2 || prev2 == original {
					break
				}
			}
		}
		m.outboundByOriginal[original] = candidate
		m.originalByOutbound[candidate] = original
	}
	return m
}

func sanitizeOpenAICodexToolName(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range trimmed {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '_' || r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), "_-")
	if out == "" {
		return "tool"
	}
	return out
}

func (m openAICodexToolNameMap) outbound(name string) string {
	original := strings.TrimSpace(name)
	if original == "" {
		return ""
	}
	if mapped, ok := m.outboundByOriginal[original]; ok && strings.TrimSpace(mapped) != "" {
		return mapped
	}
	return sanitizeOpenAICodexToolName(original)
}

func (m openAICodexToolNameMap) original(name string) string {
	outbound := strings.TrimSpace(name)
	if outbound == "" {
		return ""
	}
	if mapped, ok := m.originalByOutbound[outbound]; ok && strings.TrimSpace(mapped) != "" {
		return mapped
	}
	return outbound
}

func extractOpenAICodexOutputText(item map[string]any) string {
	if strings.TrimSpace(getStringAny(item["type"])) != "message" {
		return ""
	}
	var builder strings.Builder
	for _, raw := range castSliceAny(item["content"]) {
		part := castMapAny(raw)
		partType := strings.TrimSpace(getStringAny(part["type"]))
		if partType != "output_text" && partType != "text" {
			continue
		}
		builder.WriteString(getStringAny(part["text"]))
	}
	return builder.String()
}

func orderedOpenAICodexToolCalls(calls map[string]ToolCall, order []string) []ToolCall {
	if len(order) == 0 {
		return nil
	}
	out := make([]ToolCall, 0, len(order))
	for _, id := range order {
		tc := calls[id]
		if strings.TrimSpace(tc.Name) == "" {
			continue
		}
		out = append(out, tc)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func extractOpenAICodexErrorMessage(event map[string]any) string {
	if msg := strings.TrimSpace(getStringAny(event["message"])); msg != "" {
		return msg
	}
	if code := strings.TrimSpace(getStringAny(event["code"])); code != "" {
		return code
	}
	response := castMapAny(event["response"])
	errObj := castMapAny(response["error"])
	if msg := strings.TrimSpace(getStringAny(errObj["message"])); msg != "" {
		return msg
	}
	if len(event) == 0 {
		return "openai-codex request failed"
	}
	raw, _ := json.Marshal(event)
	if len(raw) == 0 {
		return "openai-codex request failed"
	}
	return string(raw)
}

func castMapAny(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

func castSliceAny(v any) []any {
	s, _ := v.([]any)
	if s == nil {
		return []any{}
	}
	return s
}

func getStringAny(v any) string {
	switch typed := v.(type) {
	case string:
		return typed
	default:
		return ""
	}
}

func getIntAny(v any) int {
	switch typed := v.(type) {
	case int:
		return typed
	case int32:
		return int(typed)
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		i, _ := typed.Int64()
		return int(i)
	default:
		return 0
	}
}

func firstNonEmptyAny(values ...any) string {
	for _, v := range values {
		if s := strings.TrimSpace(getStringAny(v)); s != "" {
			return s
		}
	}
	return ""
}

// toCodexUserContent converts a ChatMessage to OpenAI Responses API content blocks.
// Supports text + images (input_image with data URL).
func toCodexUserContent(msg ChatMessage) []any {
	if len(msg.ContentBlocks) == 0 {
		return []any{
			map[string]any{"type": "input_text", "text": msg.Content},
		}
	}

	blocks := make([]any, 0, len(msg.ContentBlocks)+1)
	if strings.TrimSpace(msg.Content) != "" {
		blocks = append(blocks, map[string]any{"type": "input_text", "text": msg.Content})
	}
	for _, b := range msg.ContentBlocks {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				blocks = append(blocks, map[string]any{"type": "input_text", "text": b.Text})
			}
		case "image":
			dataURL := "data:" + b.MediaType + ";base64," + b.Data
			blocks = append(blocks, map[string]any{
				"type":      "input_image",
				"image_url": dataURL,
			})
		case "document":
			// Rejected up-front in buildOpenAICodexRequestBody via
			// containsPDFDocumentBlock — this branch is unreachable in
			// production but keeps the switch exhaustive.
		}
	}
	if len(blocks) == 0 {
		return []any{map[string]any{"type": "input_text", "text": msg.Content}}
	}
	return blocks
}
