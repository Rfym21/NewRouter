package requestplugin

import (
	"container/list"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"new-router/common"
	"new-router/constant"
	"new-router/pkg/jsplugin"
	relayconstant "new-router/relay/constant"
	"new-router/relaykit/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func configureSessionTest(test *testing.T, instance, options string) {
	test.Helper()
	setInstances(test, `[{"id":`+strconv.Quote(instance)+`,"name":"Session privacy","plugin":"newrouter-redact","enabled":true,"global":true,"config":{"model":"off","categories":["api_key","email"],`+options+`}}]`)
}

func sessionChat(test *testing.T, user, token int, session, text string) maskedChat {
	test.Helper()
	body := `{"model":"gpt","messages":[{"role":"user","content":` + strconv.Quote(text) + `}]}`
	ctx, recorder := reportContext(test, body, time.Now())
	test.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	ctx.Set("id", user)
	ctx.Set("token_id", token)
	if session != "" {
		ctx.Request.Header.Set("X-NewRouter-Session-ID", session)
	}
	steps, record, apiErr := Ingress(ctx, types.RelayFormatOpenAI)
	require.Nil(test, apiErr, "%#v", steps)
	info := replyInfo(types.RelayFormatOpenAI, relayconstant.RelayModeChatCompletions)
	info.SetRequestPluginIngress(steps, record)
	finish := Reply(ctx, types.RelayFormatOpenAI, info)
	upstream, apiErr := Outbound(ctx, info, storedBody(test, ctx))
	require.Nil(test, apiErr)
	require.Nil(test, Egress(ctx, info, upstream))
	return maskedChat{Context: ctx, recorder: recorder, info: info, text: gjson.GetBytes(upstream, "messages.0.content").Str, finish: finish}
}

func sessionAnswer(chat maskedChat, text string) string {
	writeAnswer(chat.Context, chatAnswer(text))
	chat.finish()
	return gjson.Get(chat.recorder.Body.String(), "choices.0.message.content").Str
}

func TestNewRouterRedactSessionIsolation(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true`)
	session := test.Name() + strconv.FormatInt(time.Now().UnixNano(), 36)
	first := sessionChat(test, 5, 9, session, redactEmail)
	marker := first.text
	require.Regexp(test, `^\{\{NR_EMAIL_[a-f0-9]{16}\}\}$`, marker)
	assert.Equal(test, marker, sessionAnswer(sessionChat(test, 5, 9, session, "before completion"), marker))
	assert.Equal(test, redactEmail, sessionAnswer(first, marker))
	second := sessionChat(test, 5, 9, session, "continue")
	beforeHistory := GetRedactionStats().HistoryRestored
	second.Writer.Header().Set("Content-Type", "text/event-stream")
	for _, chunk := range []string{chatChunk(marker[:1], ""), chatChunk(marker[1:], ""), chatChunk("", "stop"), "data: [DONE]\n\n"} {
		_, err := second.Writer.Write([]byte(chunk))
		require.NoError(test, err)
	}
	second.finish()
	assert.Equal(test, redactEmail, chatText(second.recorder.Body.String()))
	assert.Equal(test, beforeHistory+1, GetRedactionStats().HistoryRestored)
	for _, other := range []struct {
		user, token int
		session     string
	}{
		{6, 9, session}, {5, 10, session}, {5, 9, session + "other"},
		{5, 9, ""}, {5, 9, "invalid session"}, {0, 9, session}, {5, 0, session},
	} {
		chat := sessionChat(test, other.user, other.token, other.session, "continue")
		assert.Equal(test, marker, sessionAnswer(chat, marker), "%+v", other)
		if other.user == 0 || other.token == 0 || other.session == "" || other.session == "invalid session" {
			local := sessionChat(test, other.user, other.token, other.session, redactEmail)
			require.NotEqual(test, redactEmail, local.text)
			assert.Equal(test, redactEmail, sessionAnswer(local, local.text))
			next := sessionChat(test, other.user, other.token, other.session, "continue")
			assert.Equal(test, local.text, sessionAnswer(next, local.text))
		}
	}
	dry := DryRun(test.Context(), DryRunInput{
		Format: string(types.RelayFormatOpenAI), Model: "gpt", User: jsplugin.TransformUser{ID: 5}, Reply: &marker,
		Body: []byte(`{"session_id":` + strconv.Quote(session) + `,"messages":[{"role":"user","content":"continue"}]}`),
	})
	require.Nil(test, dry.Failed)
	require.Nil(test, dry.Rejected)
	assert.Equal(test, marker, gjson.GetBytes(dry.Reply, "text").Str)
	configureSessionTest(test, "other", `"sessionMemory":true`)
	assert.Equal(test, marker, sessionAnswer(sessionChat(test, 5, 9, session, "continue"), marker))
	configureSessionTest(test, "main", `"sessionMemory":true,"words":["Extra"]`)
	assert.Equal(test, marker, sessionAnswer(sessionChat(test, 5, 9, session, "continue"), marker))
	configureSessionTest(test, "main", `"sessionMemory":false`)
	withoutMemory := sessionChat(test, 5, 9, session, redactEmail)
	assert.Equal(test, redactEmail, sessionAnswer(withoutMemory, withoutMemory.text))
	assert.Equal(test, withoutMemory.text, sessionAnswer(sessionChat(test, 5, 9, session, "continue"), withoutMemory.text))
}

func TestNewRouterRedactSessionTypedMemory(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true`)
	session := test.Name() + strconv.FormatInt(time.Now().UnixNano(), 36)
	known := sessionChat(test, 5, 9, session, "token=orchard")
	redacted := known.text
	require.NotContains(test, redacted, "orchard")
	require.Equal(test, "token=orchard", sessionAnswer(known, redacted))
	lookup := sessionChat(test, 5, 9, session, "orchard")
	require.Equal(test, strings.TrimPrefix(redacted, "token="), lookup.text)
	assert.Equal(test, "orchard", sessionAnswer(lookup, lookup.text))
	other := sessionChat(test, 6, 9, session, "orchard")
	require.Equal(test, "orchard", other.text)
	assert.Equal(test, redacted, sessionAnswer(other, redacted))
}

func TestNewRouterRedactSessionKnownValue(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true`)
	session := test.Name() + strconv.FormatInt(time.Now().UnixNano(), 36)
	const value = "CobaltHillLimeYellowPine"
	first := sessionChat(test, 5, 9, session, "Bearer "+value)
	marker := strings.TrimPrefix(first.text, "Bearer ")
	require.Regexp(test, `^\{\{NR_API_KEY_[a-f0-9]{16}\}\}$`, marker)
	assert.Equal(test, "ok", sessionAnswer(first, "ok"))
	second := sessionChat(test, 5, 9, session, "🔎 "+value+" / "+value)
	assert.Equal(test, "🔎 "+marker+" / "+marker, second.text)
	assert.Equal(test, value, sessionAnswer(second, marker))
	other := sessionChat(test, 5, 9, session+"other", value)
	assert.Equal(test, value, other.text)
	assert.Equal(test, marker, sessionAnswer(other, marker))
	configureSessionTest(test, "another", `"sessionMemory":true`)
	sibling := sessionChat(test, 5, 9, session, value)
	assert.Equal(test, value, sibling.text)
	assert.Equal(test, marker, sessionAnswer(sibling, marker))
	configureSessionTest(test, "main", `"sessionMemory":true,"ignoreCase":true`)
	updated := sessionChat(test, 5, 9, session, value)
	assert.Equal(test, value, updated.text)
	assert.Equal(test, marker, sessionAnswer(updated, marker))
}

func TestNewRouterRedactSessionKnownValueLimit(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true`)
	session := test.Name() + strconv.FormatInt(time.Now().UnixNano(), 36)
	const value = "CobaltHillLimeYellowPine"
	first := sessionChat(test, 5, 9, session, "Bearer "+value)
	require.Contains(test, first.text, "{{NR_API_KEY_")
	require.Equal(test, "ok", sessionAnswer(first, "ok"))
	text := strings.Repeat(value+" ", 4100)
	ctx, _ := reportContext(test, `{"model":"gpt","messages":[{"role":"user","content":`+strconv.Quote(text)+`}]}`, time.Now())
	test.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	ctx.Set("id", 5)
	ctx.Set("token_id", 9)
	ctx.Request.Header.Set("X-NewRouter-Session-ID", session)
	_, _, apiErr := Ingress(ctx, types.RelayFormatOpenAI)
	require.NotNil(test, apiErr)
	assert.Equal(test, types.ErrorCodeRequestPluginFailed, apiErr.GetErrorCode())
	assert.NotContains(test, apiErr.Error(), value)
}

func TestNewRouterRedactSessionCustomRuleOverride(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true,"rules":[{"pattern":"CobaltHill","action":"mask"}],"actions":[{"category":"custom","action":"block"}]`)
	session := test.Name() + strconv.FormatInt(time.Now().UnixNano(), 36)
	first := sessionChat(test, 5, 9, session, "CobaltHill")
	require.Contains(test, first.text, "{{NR_CUSTOM_")
	require.Equal(test, "ok", sessionAnswer(first, "ok"))
	second := sessionChat(test, 5, 9, session, "CobaltHill")
	assert.Equal(test, first.text, second.text)
	assert.Equal(test, "CobaltHill", sessionAnswer(second, second.text))
}

func TestNewRouterRedactSessionFailedTurn(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true`)
	for index, sample := range []struct {
		status int
		body   string
	}{
		{http.StatusBadGateway, `{"error":"unavailable"}`},
		{http.StatusOK, `{"error":{"message":"failed"}}`},
		{http.StatusOK, `{"status":"incomplete"}`},
		{http.StatusOK, `{"choices":[`},
	} {
		session := test.Name() + strconv.Itoa(index) + strconv.FormatInt(time.Now().UnixNano(), 36)
		failed := sessionChat(test, 5, 9, session, redactEmail)
		failed.Writer.Header().Set("Content-Type", "application/json")
		failed.Writer.WriteHeader(sample.status)
		_, err := failed.Writer.Write([]byte(sample.body))
		require.NoError(test, err)
		failed.finish()
		assert.Equal(test, failed.text, sessionAnswer(sessionChat(test, 5, 9, session, "continue"), failed.text), sample.body)
	}
}

func TestNewRouterRedactSessionStreamCommit(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true`)
	for _, sample := range []struct {
		name, end string
		success   bool
	}{
		{"completed", chatChunk("", "stop"), true},
		{"error", "data: {\"error\":{\"message\":\"unavailable\"}}\n\n", false},
		{"errorEvent", "event: error\ndata: {\"message\":\"failed\"}\n\n", false},
		{"compactError", "event:error\ndata:{\"message\":\"failed\"}\n\n", false},
		{"failed", "data: {\"type\":\"response.failed\"}\n\n", false},
		{"cancelled", "data: {\"type\":\"response.cancelled\"}\n\n", false},
	} {
		test.Run(sample.name, func(test *testing.T) {
			session := "stream-" + sample.name + strconv.FormatInt(time.Now().UnixNano(), 36)
			first := sessionChat(test, 5, 9, session, redactEmail)
			first.Writer.Header().Set("Content-Type", "text/event-stream")
			_, err := first.Writer.Write([]byte(chatChunk("partial", "") + sample.end + "data: [DONE]\n\n"))
			require.NoError(test, err)
			first.finish()
			want := first.text
			if sample.success {
				want = redactEmail
			}
			assert.Equal(test, want, sessionAnswer(sessionChat(test, 5, 9, session, "continue"), first.text))
		})
	}
}

func TestNewRouterRedactSessionInterruptedStream(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true`)
	for _, sample := range []struct{ name, stream string }{
		{"ping", ": keepalive\n\n"},
		{"partial", chatChunk("partial", "")},
		{"broken", "data: {\"choices\":[\n\n"},
	} {
		test.Run(sample.name, func(test *testing.T) {
			session := "interrupted-" + sample.name + strconv.FormatInt(time.Now().UnixNano(), 36)
			first := sessionChat(test, 5, 9, session, redactEmail)
			first.Writer.Header().Set("Content-Type", "text/event-stream")
			_, err := first.Writer.WriteString(sample.stream)
			require.NoError(test, err)
			first.finish()
			next := sessionChat(test, 5, 9, session, "continue")
			assert.Equal(test, first.text, sessionAnswer(next, first.text))
		})
	}
}

func TestNewRouterRedactSessionSocketCommit(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true`)
	for _, event := range []string{"response.completed", "response.cancelled"} {
		session := event + strconv.FormatInt(time.Now().UnixNano(), 36)
		turn := func(input, output string) (string, string) {
			body := `{"model":"gpt","conversation":{"id":` + strconv.Quote(session) + `},"input":` + strconv.Quote(input) + `}`
			ctx, _ := reportContext(test, body, time.Now())
			test.Cleanup(func() { common.CleanupBodyStorage(ctx) })
			ctx.Request.URL.Path = "/v1/responses"
			_, _, _, apiErr := SocketIngress(ctx, types.RelayFormatOpenAIResponses)
			require.Nil(test, apiErr)
			info := replyInfo(types.RelayFormatOpenAIResponses, relayconstant.RelayModeResponses)
			socket := ResponsesSocket(ctx, info, func([]byte) {})
			require.NotNil(test, socket)
			terminal := socket.Terminal([]byte(`{"type":"` + event + `","response":{"output":[{"type":"message","content":[{"type":"output_text","text":` + strconv.Quote(output) + `}]}]}}`))
			require.Nil(test, socket.Stopped())
			return gjson.GetBytes(storedBody(test, ctx), "input").Str, gjson.GetBytes(terminal, "response.output.0.content.0.text").Str
		}
		marker, _ := turn(redactEmail, "ok")
		require.Contains(test, marker, "{{NR_EMAIL_")
		_, got := turn("continue", marker)
		want := marker
		if event == "response.completed" {
			want = redactEmail
		}
		assert.Equal(test, want, got, event)
	}
}

func TestNewRouterRedactSessionRetry(test *testing.T) {
	setupNewRouterRedact(test)
	setInstances(test, `[
		{"id":"first","name":"First","plugin":"newrouter-redact","enabled":true,"config":{"model":"off","sessionMemory":true,"words":["Cobalt"]}},
		{"id":"second","name":"Second","plugin":"newrouter-redact","enabled":true,"config":{"model":"off","sessionMemory":true,"words":["Copper"]}}
	]`)
	session := test.Name() + strconv.FormatInt(time.Now().UnixNano(), 36)
	body := func(text string) string {
		return `{"model":"gpt","metadata":{"session_id":` + strconv.Quote(session) + `},"messages":[{"role":"user","content":` + strconv.Quote(text) + `}]}`
	}
	ctx, recorder := reportContext(test, body("Cobalt Copper"), time.Now())
	test.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	_, _, apiErr := Ingress(ctx, types.RelayFormatOpenAI)
	require.Nil(test, apiErr)
	markers := make([]string, 2)
	for attempt, instance := range []string{"first", "second"} {
		info := newInfo(instance)
		info.RetryIndex = attempt
		info.ChannelId += attempt
		info.RelayMode = relayconstant.RelayModeChatCompletions
		common.SetContextKey(ctx, constant.ContextKeyChannelId, info.ChannelId)
		common.SetContextKey(ctx, constant.ContextKeyChannelSetting, info.ChannelSetting)
		finish := Reply(ctx, types.RelayFormatOpenAI, info)
		upstream, apiErr := Outbound(ctx, info, storedBody(test, ctx))
		require.Nil(test, apiErr)
		require.Nil(test, Egress(ctx, info, upstream))
		parts := strings.Fields(gjson.GetBytes(upstream, "messages.0.content").Str)
		require.Len(test, parts, 2)
		markers[attempt] = parts[attempt]
		require.Contains(test, markers[attempt], "{{NR_TERM_")
		if attempt == 1 {
			writeAnswer(ctx, chatAnswer(strings.Join(markers, " ")))
		}
		finish()
	}
	want := markers[0] + " Copper"
	assert.Equal(test, want, gjson.Get(recorder.Body.String(), "choices.0.message.content").Str)
	next, result := reportContext(test, body("continue"), time.Now())
	test.Cleanup(func() { common.CleanupBodyStorage(next) })
	_, _, apiErr = Ingress(next, types.RelayFormatOpenAI)
	require.Nil(test, apiErr)
	info := newInfo("first", "second")
	info.RelayMode = relayconstant.RelayModeChatCompletions
	common.SetContextKey(next, constant.ContextKeyChannelSetting, info.ChannelSetting)
	finish := Reply(next, types.RelayFormatOpenAI, info)
	upstream, apiErr := Outbound(next, info, storedBody(test, next))
	require.Nil(test, apiErr)
	require.Nil(test, Egress(next, info, upstream))
	writeAnswer(next, chatAnswer(strings.Join(markers, " ")))
	finish()
	assert.Equal(test, want, gjson.Get(result.Body.String(), "choices.0.message.content").Str)
}

func TestNewRouterRedactSessionSource(test *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	body := []byte(`{"metadata":{"session_id":"body-1"}}`)
	assert.Equal(test, "metadata.session_id:body-1", redactionSession(request, body))
	assert.Equal(test, "conversation.id:conv-2", redactionSession(request, []byte(`{"conversation":{"id":"conv-2"}}`)))
	assert.Empty(test, redactionSession(request, []byte(`{"user":"demo","prompt_cache_key":"common"}`)))
	request.Header.Set("X-NewRouter-Session-ID", "chat-3")
	assert.Equal(test, "X-NewRouter-Session-ID:chat-3", redactionSession(request, body))
	request.Header.Add("X-NewRouter-Session-ID", "chat-4")
	assert.Empty(test, redactionSession(request, body))
	request.Header.Set("X-NewRouter-Session-ID", strings.Repeat("x", 193))
	assert.Empty(test, redactionSession(request, body))
}

func TestNewRouterRedactSessionExpiry(test *testing.T) {
	synctest.Test(test, func(test *testing.T) {
		memory := redactionMemory{sessions: make(map[string]*list.Element)}
		entries := map[string]placeholderEntry{"first": {value: "value"}}
		memory.remember("older", entries)
		time.Sleep(redactionTTL / 2)
		memory.remember("newer", entries)
		time.Sleep(redactionTTL / 2)
		synctest.Wait()
		memory.mu.Lock()
		assert.NotContains(test, memory.sessions, "older")
		assert.Contains(test, memory.sessions, "newer")
		memory.mu.Unlock()
		time.Sleep(redactionTTL / 2)
		synctest.Wait()
		memory.mu.Lock()
		defer memory.mu.Unlock()
		assert.Empty(test, memory.sessions)
		assert.Zero(test, memory.size)
		assert.Nil(test, memory.timer)
	})
}

func TestNewRouterRedactSessionRetainsRecentWrites(test *testing.T) {
	memory := redactionMemory{sessions: make(map[string]*list.Element)}
	remember := func(marker string) {
		memory.remember("scope", map[string]placeholderEntry{marker: {value: "value"}})
	}
	for index := range maxSessionEntries {
		remember(strconv.Itoa(index))
	}
	defer memory.timer.Stop()
	remember("0")
	remember("new")
	saved := make(map[string]placeholderEntry)
	memory.lookup("scope", saved)
	require.Len(test, saved, maxSessionEntries)
	assert.Contains(test, saved, "0")
	assert.Contains(test, saved, "new")
	assert.NotContains(test, saved, "1")
}

func TestNewRouterRedactSessionBounds(test *testing.T) {
	memory := redactionMemory{sessions: make(map[string]*list.Element)}
	var workers sync.WaitGroup
	for index := range maxSessionEntries + 1 {
		workers.Go(func() {
			marker := strconv.Itoa(index)
			memory.remember("shared", map[string]placeholderEntry{marker: {value: "value", late: true, attempt: 2}})
			memory.lookup("shared", make(map[string]placeholderEntry))
		})
	}
	workers.Wait()
	defer memory.timer.Stop()
	saved := make(map[string]placeholderEntry)
	memory.lookup("shared", saved)
	require.Len(test, saved, maxSessionEntries)
	for _, entry := range saved {
		assert.True(test, entry.history)
		assert.False(test, entry.late)
		assert.Zero(test, entry.attempt)
	}
	large := strings.Repeat("z", maxPlaceholderValue)
	memory.remember("large", map[string]placeholderEntry{"one": {value: large}, "two": {value: large}})
	clear(saved)
	memory.lookup("large", saved)
	require.Len(test, saved, 1)
	for index := range maxHistorySize/maxPlaceholderValue + 1 {
		memory.remember(strconv.Itoa(index), map[string]placeholderEntry{"marker": {value: large}})
	}
	assert.LessOrEqual(test, memory.size, maxHistorySize)
	assert.NotContains(test, memory.sessions, "shared")
	assert.NotContains(test, memory.sessions, "large")
}
