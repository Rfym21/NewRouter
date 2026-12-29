package claude

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"new-router/common"
	"new-router/constant"
	relaycommon "new-router/relay/common"
	"new-router/relaykit/dto"
	"new-router/relaykit/types"
)

func TestClaudeResponsesStreamPreservesTextAndForcedCacheBilling(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	body := strings.Join([]string{
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-test","content":[],"usage":{"input_tokens":5,"cache_creation_input_tokens":3,"cache_read_input_tokens":7,"output_tokens":0}}}`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello "}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"world"}}`,
		`data: {"type":"content_block_stop","index":0}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
		`data: {"type":"message_stop"}`, `data: [DONE]`, "",
	}, "\n")
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	common.SetContextKey(c, constant.ContextKeyClaudeForceCacheInjected, true)
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}
	info := &relaycommon.RelayInfo{
		OriginModelName: "client-model", IsStream: true, DisablePing: true, RelayFormat: types.RelayFormatOpenAIResponses,
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-test", ChannelSetting: dto.ChannelSettings{UnifyRequestResponseModelNameEnabled: true}},
	}
	usage, apiErr := ClaudeResponsesStreamHandler(c, resp, info)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	require.Equal(t, 15, usage.PromptTokens)
	require.Zero(t, usage.PromptTokensDetails.CachedTokens)
	require.Zero(t, usage.PromptTokensDetails.CacheCreationTokensTotal())
	require.NotNil(t, usage.BillingUsage)
	canonical, ok := usage.BillingUsage.CanonicalUsage()
	require.True(t, ok)
	require.Equal(t, 15, canonical.PromptTokens)
	require.Zero(t, canonical.PromptTokensDetails.CachedTokens)
	var content strings.Builder
	for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if gjson.Get(data, "type").String() == "response.output_text.delta" {
			content.WriteString(gjson.Get(data, "delta").String())
		}
	}
	require.Equal(t, "hello world", content.String())
	require.Contains(t, recorder.Body.String(), `"model":"client-model"`)
}

func TestForcedCacheRewriteUpdatesAuthoritativeBillingUsage(t *testing.T) {
	usage := &dto.ClaudeUsage{InputTokens: 5, OutputTokens: 4, CacheReadInputTokens: 7, CacheCreationInputTokens: 3}
	usage.BillingUsage = dto.NewClaudeMessagesBillingUsage(usage)
	applyClaudeUsageRewrites(usage, true, false, 0)
	canonical, ok := usage.BillingUsage.CanonicalUsage()
	require.True(t, ok)
	require.Equal(t, 15, canonical.PromptTokens)
	require.Zero(t, canonical.PromptTokensDetails.CachedTokens)
	require.Zero(t, canonical.PromptTokensDetails.CacheCreationTokensTotal())
}

func TestClaudeNativeStreamRewritesCacheBeforeFillingMissingCounters(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	common.SetContextKey(c, constant.ContextKeyClaudeCache1hAs5m, true)
	common.SetContextKey(c, constant.ContextKeyClaudeCacheReadMinRatio, 0.5)
	info := &relaycommon.RelayInfo{
		OriginModelName: "client-model", RelayFormat: types.RelayFormatClaude,
		ChannelMeta:  &relaycommon.ChannelMeta{UpstreamModelName: "claude-test", ChannelSetting: dto.ChannelSettings{UnifyRequestResponseModelNameEnabled: true}},
		StreamStatus: relaycommon.NewStreamStatus(),
	}
	stream := NewStream(c, info)
	for _, frame := range []string{
		`{"type":"message_start","message":{"id":"msg_1","model":"claude-test","usage":{"input_tokens":2}}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3,"cache_creation_input_tokens":8,"cache_creation":{"ephemeral_1h_input_tokens":8}}}`,
		`{"type":"message_stop"}`,
	} {
		require.Nil(t, stream.HandleData(c, info, frame))
	}
	usage, apiErr := stream.Finish(c, info, nil)
	require.Nil(t, apiErr)
	require.Equal(t, 4, usage.PromptTokensDetails.CachedTokens)
	require.Equal(t, 4, usage.ClaudeCacheCreation5mTokens)
	require.Zero(t, usage.ClaudeCacheCreation1hTokens)
	require.Contains(t, recorder.Body.String(), `"model":"client-model"`)
	var delta gjson.Result
	for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok && gjson.Get(data, "type").Str == "message_delta" {
			delta = gjson.Get(data, "usage")
		}
	}
	require.EqualValues(t, 2, delta.Get("input_tokens").Int())
	require.EqualValues(t, 4, delta.Get("cache_read_input_tokens").Int())
	require.EqualValues(t, 4, delta.Get("cache_creation_input_tokens").Int())
	require.EqualValues(t, 4, delta.Get("cache_creation.ephemeral_5m_input_tokens").Int())
	require.Zero(t, delta.Get("cache_creation.ephemeral_1h_input_tokens").Int())
}
