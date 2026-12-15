package requestplugin

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"new-router/common"
	"new-router/constant"
	"new-router/i18n"
	"new-router/pkg/jsplugin"
	relaycommon "new-router/relay/common"
	relayconstant "new-router/relay/constant"
	"new-router/relaykit/dto"
	"new-router/relaykit/types"
	"new-router/setting/request_plugin_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	redactEmail = "nr-test" + "@example.org"
	redactWord  = "OddField\"line\npath\\name"
)

func setupNewRouterRedact(t *testing.T, reportURL ...string) {
	t.Helper()
	require.NoError(t, i18n.Init())
	plugin, found := jsplugin.DefaultRegistry.Generation().Get("newrouter-redact")
	require.True(t, found)
	config, err := plugin.ValidateConfig([]byte(`{"model":"off","words":[` + strconv.Quote(redactWord) + `]}`))
	require.NoError(t, err)
	report, err := jsplugin.DefaultRegistry.Register(`export const meta = {apiVersion: 1, key: "nr-observer", name: "Observer", version: "1.0.0", author: {name: "Test"},
configSchema:{type:"object",properties:{url:{type:"string",title:"URL",format:"url"}}}};
export function report(ctx, record) {
  if (ctx.config.url) utils.fetch({url:ctx.config.url,method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(record)});
}`, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = jsplugin.DefaultRegistry.Unregister(report.Meta.Key) })
	observer := `{}`
	if len(reportURL) > 0 {
		observer = `{"url":"` + reportURL[0] + `"}`
	}
	setInstances(t, `[
		{"id":"nr","name":"Privacy","plugin":"newrouter-redact","enabled":true,"global":true,"config":`+string(config)+`},
		{"id":"observer","name":"Observer","plugin":"nr-observer","enabled":true,"global":true,"config":`+observer+`}
	]`)
}

type maskedChat struct {
	*gin.Context
	recorder *httptest.ResponseRecorder
	info     *relaycommon.RelayInfo
	text     string
	finish   func()
}

func redactedChat(t *testing.T, userID, tokenID int, text string) maskedChat {
	t.Helper()
	body := `{"model":"gpt","messages":[{"role":"user","content":` + strconv.Quote(text) + `}]}`
	ctx, recorder := reportContext(t, body, time.Now())
	t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	ctx.Set("id", userID)
	ctx.Set("token_id", tokenID)
	steps, record, apiErr := Ingress(ctx, types.RelayFormatOpenAI)
	require.Nil(t, apiErr, "%#v", steps)
	require.NotEmpty(t, stepOf(t, steps, "nr", StageIngress).Findings)
	info := replyInfo(types.RelayFormatOpenAI, relayconstant.RelayModeChatCompletions)
	info.SetRequestPluginIngress(steps, record)
	finish := Reply(ctx, types.RelayFormatOpenAI, info)
	upstream, apiErr := Outbound(ctx, info, storedBody(t, ctx))
	require.Nil(t, apiErr)
	require.Nil(t, Egress(ctx, info, upstream))
	require.NotContains(t, string(upstream), redactEmail)
	require.NotContains(t, string(upstream), "OddField")
	return maskedChat{Context: ctx, recorder: recorder, info: info, text: gjson.GetBytes(upstream, "messages.0.content").Str, finish: finish}
}

func TestNewRouterRedactIsolation(t *testing.T) {
	setupNewRouterRedact(t)
	turn := func(userID, tokenID int, text, previous string) string {
		chat := redactedChat(t, userID, tokenID, text)
		require.Regexp(t, `^\{\{NR_EMAIL_[a-f0-9]{16}\}\}$`, chat.text)
		writeAnswer(chat.Context, chatAnswer(chat.text+" "+previous))
		chat.finish()
		assert.Equal(t, text+" "+previous, gjson.Get(chat.recorder.Body.String(), "choices.0.message.content").Str)
		return chat.text
	}
	first := turn(5, 9, redactEmail, "")
	assert.Equal(t, first, turn(5, 9, redactEmail, ""))
	assert.NotEqual(t, first, turn(6, 9, redactEmail, first))
	assert.NotEqual(t, first, turn(5, 10, redactEmail, first))
	assert.NotEqual(t, first, turn(5, 9, "other-"+redactEmail, first))
}

func TestNewRouterRedactDryRun(t *testing.T) {
	setupNewRouterRedact(t)
	input := DryRunInput{
		Format: string(types.RelayFormatOpenAI), Model: "gpt", User: jsplugin.TransformUser{ID: 5},
		Body: []byte(`{"model":"gpt","messages":[{"role":"user","content":"` + redactEmail + `"}]}`),
	}
	run := func() DryRunResult {
		t.Helper()
		result := DryRun(t.Context(), input)
		require.Nil(t, result.Failed)
		require.Nil(t, result.Rejected)
		return result
	}
	marker := gjson.GetBytes(run().Body, "messages.0.content").Str
	require.Regexp(t, `^\{\{NR_EMAIL_[a-f0-9]{16}\}\}$`, marker)
	reply := "Contact " + marker
	input.Reply = &reply
	result := run()
	assert.Equal(t, marker, gjson.GetBytes(result.Body, "messages.0.content").Str)
	assert.Equal(t, "Contact "+redactEmail, gjson.GetBytes(result.Reply, "text").Str)
	input.User.ID++
	assert.Equal(t, reply, gjson.GetBytes(run().Reply, "text").Str)
}

func TestNewRouterRedactOverrideHasNoPrivateCallbacks(t *testing.T) {
	registry := jsplugin.DefaultRegistry
	builtin, found := registry.Get("newrouter-redact")
	require.True(t, found && registry.IsFactory(builtin))
	override, err := registry.Register(`export const meta = {apiVersion: 1, key: "newrouter-redact", name: "Override", version: "1.0.0", author: {name: "Test"}};
export function ingress() {
  if (utils.astrlinkGuard("sample") !== null) throw new Error("model callback available");
  try { utils.placeholder("TERM", "sample"); }
  catch { return {action: "continue", findings: [{rule: "callbacks_denied", count: 1}]}; }
  throw new Error("placeholder callback available");
}`, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, registry.Unregister(override.Meta.Key))
		restored, found := registry.Get(override.Meta.Key)
		require.True(t, found)
		assert.Same(t, builtin, restored)
	})
	require.False(t, registry.IsFactory(override))
	plan := newPlanOf([]request_plugin_setting.Instance{{ID: "nr", Name: "Override", Plugin: override.Meta.Key, Enabled: true, Global: true}})
	require.NotNil(t, plan)
	require.Same(t, override, plan.plugins[override.Meta.Key])
	require.Nil(t, plan.redactor)
	outcome := plan.Run(t.Context(), Call{Stage: StageIngress, Format: string(types.RelayFormatOpenAI), Body: []byte(`{"model":"gpt"}`)})
	require.Nil(t, outcome.Failed)
	require.Nil(t, outcome.Rejected)
	require.Len(t, outcome.Steps, 1)
	require.Len(t, outcome.Steps[0].Findings, 1)
	assert.Equal(t, "callbacks_denied", outcome.Steps[0].Findings[0].Rule)
}

func TestNewRouterRedactChannelRetry(t *testing.T) {
	setupNewRouterRedact(t)
	setInstances(t, `[
		{"id":"early","name":"Early","plugin":"newrouter-redact","enabled":true,"global":true,"config":{"model":"off","categories":["email"]}},
		{"id":"first","name":"First","plugin":"newrouter-redact","enabled":true,"config":{"model":"off","words":["One"]}},
		{"id":"second","name":"Second","plugin":"newrouter-redact","enabled":true,"config":{"model":"off","words":["Two"]}}
	]`)
	ctx, recorder := reportContext(t, `{"model":"gpt","messages":[{"role":"user","content":"`+redactEmail+` One Two"}]}`, time.Now())
	t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	steps, record, apiErr := Ingress(ctx, types.RelayFormatOpenAI)
	require.Nil(t, apiErr)
	require.Len(t, steps, 1)
	info := replyInfo(types.RelayFormatOpenAI, relayconstant.RelayModeChatCompletions)
	info.SetRequestPluginIngress(steps, record)
	var first, early string
	for attempt, instance := range []string{"first", "second"} {
		info.RetryIndex = attempt
		info.ChannelId = 7 + attempt
		info.ChannelSetting = dto.ChannelSettings{RequestPlugins: []string{instance}}
		common.SetContextKey(ctx, constant.ContextKeyChannelSetting, info.ChannelSetting)
		finish := Reply(ctx, types.RelayFormatOpenAI, info)
		upstream, apiErr := Outbound(ctx, info, storedBody(t, ctx))
		require.Nil(t, apiErr)
		require.Nil(t, Egress(ctx, info, upstream))
		parts := strings.Fields(gjson.GetBytes(upstream, "messages.0.content").Str)
		require.Len(t, parts, 3)
		require.Contains(t, parts[attempt+1], "{{NR_TERM_")
		if attempt == 0 {
			early, first = parts[0], parts[1]
			require.Contains(t, early, "{{NR_EMAIL_")
			assert.Equal(t, "Two", parts[2])
		} else {
			assert.Equal(t, early, parts[0])
			assert.Equal(t, "One", parts[1])
			writeAnswer(ctx, chatAnswer(early+" "+first+" "+parts[2]))
		}
		finish()
	}
	assert.Equal(t, redactEmail+" "+first+" Two", gjson.Get(recorder.Body.String(), "choices.0.message.content").Str)
}

func TestNewRouterRedactLateIngressReport(t *testing.T) {
	server, received := newService(t)
	setupNewRouterRedact(t)
	setInstances(t, `[
		{"id":"late","name":"Late","plugin":"newrouter-redact","enabled":true,"config":{"model":"off","categories":["email"]}},
		{"id":"observer","name":"Observer","plugin":"nr-observer","enabled":true,"global":true,"config":{"url":"`+server.URL+`"}}
	]`)
	ctx, recorder := reportContext(t, `{"model":"gpt","messages":[{"role":"user","content":"`+redactEmail+`"}]}`, time.Now())
	t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	steps, record, apiErr := Ingress(ctx, types.RelayFormatOpenAI)
	require.Nil(t, apiErr)
	require.Empty(t, steps)
	info := newInfo("late")
	info.RelayMode = relayconstant.RelayModeChatCompletions
	info.SetRequestPluginIngress(steps, record)
	common.SetContextKey(ctx, constant.ContextKeyChannelSetting, info.ChannelSetting)
	common.SetContextKey(ctx, constant.ContextKeyChannelId, info.ChannelId)
	finish := Reply(ctx, types.RelayFormatOpenAI, info)
	upstream, apiErr := Outbound(ctx, info, storedBody(t, ctx))
	require.Nil(t, apiErr)
	require.Nil(t, Egress(ctx, info, upstream))
	require.NotEmpty(t, stepOf(t, info.RequestPluginSteps, "late", StageIngress).Findings)
	require.Equal(t, redactEmail, gjson.GetBytes(storedBody(t, ctx), "messages.0.content").Str)
	marker := gjson.GetBytes(upstream, "messages.0.content").Str
	require.Regexp(t, `^\{\{NR_EMAIL_[a-f0-9]{16}\}\}$`, marker)
	writeAnswer(ctx, chatAnswer(marker))
	finish()
	assert.Equal(t, redactEmail, gjson.Get(recorder.Body.String(), "choices.0.message.content").Str)
	Report(ctx, types.RelayFormatOpenAI, info, nil, nil)
	job := gjson.Parse(receive(t, received).Body)
	assert.NotContains(t, job.Raw, redactEmail)
	assert.Equal(t, marker, job.Get("response.body.choices.0.message.content").Str)
	if body := job.Get("request.body"); body.Exists() && body.Type != gjson.Null {
		assert.Equal(t, marker, body.Get("messages.0.content").Str)
	}
}

func TestNewRouterRedactReadOnlyIngress(t *testing.T) {
	setupNewRouterRedact(t)
	setInstances(t, `[{"id":"late","name":"Privacy","plugin":"newrouter-redact","enabled":true,"config":{"model":"off"}}]`)
	for _, sample := range []struct {
		name, value, rejection string
	}{
		{"clean", "a public message", ""},
		{"sensitive", redactEmail, "redaction_read_only"},
		{"unavailable", "", "redaction_unchecked"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			body := `{"model":"gpt","messages":[{"role":"user","content":` + strconv.Quote(sample.value) + `}]}`
			ctx := newContext(body, "default")
			t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
			steps, _, apiErr := Ingress(ctx, types.RelayFormatOpenAI)
			require.Nil(t, apiErr)
			require.Empty(t, steps)
			var storage common.BodyStorage
			if sample.value != "" {
				var err error
				storage, err = common.GetBodyStorage(ctx)
				require.NoError(t, err)
			}
			info := newInfo("late")
			apiErr = PassThrough(ctx, info, storage)
			if sample.rejection == "" {
				require.Nil(t, apiErr)
				assert.Equal(t, "continue", stepOf(t, info.RequestPluginSteps, "late", StageIngress).Action)
			} else {
				require.NotNil(t, apiErr)
				assert.Equal(t, types.ErrorCodeRequestRejected, apiErr.GetErrorCode())
				require.NotEmpty(t, info.RequestPluginRecord)
				require.NotNil(t, info.RequestPluginRecord[0].Rejected)
				assert.Equal(t, sample.rejection, info.RequestPluginRecord[0].Rejected.Code)
			}
			assert.False(t, planOf(ctx).hasPlaceholders(0))
			assert.JSONEq(t, body, string(storedBody(t, ctx)))
		})
	}
}

func TestNewRouterRedactChatJSON(t *testing.T) {
	server, received := newService(t)
	setupNewRouterRedact(t, server.URL)
	chat := redactedChat(t, 5, 9, redactEmail+" "+redactWord)
	email, word, found := strings.Cut(chat.text, " ")
	require.True(t, found)
	require.Contains(t, email, "{{NR_EMAIL_")
	require.Contains(t, word, "{{NR_TERM_")
	answer := fmt.Sprintf(`{"choices":[{"index":0,"message":{"role":"assistant","content":"%s, new@example.org","tool_calls":[{"type":"function","id":"%s","function":{"name":"save","arguments":"{\"value\":\"%s\"}"}}]}}],"usage":{"total_tokens":123}}`, email, email, word)
	writeAnswer(chat.Context, answer)
	chat.finish()
	recorder := chat.recorder
	require.True(t, gjson.ValidBytes(recorder.Body.Bytes()))
	assert.Equal(t, strconv.Itoa(recorder.Body.Len()), recorder.Header().Get("Content-Length"))
	message := gjson.Get(recorder.Body.String(), "choices.0.message")
	assert.Equal(t, redactEmail+", new@example.org", message.Get("content").Str)
	assert.Equal(t, email, message.Get("tool_calls.0.id").Str)
	arguments := message.Get("tool_calls.0.function.arguments").Str
	require.True(t, gjson.Valid(arguments))
	assert.Equal(t, redactWord, gjson.Get(arguments, "value").Str)
	assert.Equal(t, int64(123), gjson.Get(recorder.Body.String(), "usage.total_tokens").Int())
	audit, err := common.Marshal([]any{chat.info.RequestPluginRecord, chat.info.RequestPluginSteps})
	require.NoError(t, err)
	assert.NotContains(t, string(audit), redactEmail)
	assert.NotContains(t, string(audit), "OddField")
	require.NotNil(t, planOf(chat.Context).response)
	assert.JSONEq(t, answer, string(planOf(chat.Context).response.kept))
	Report(chat.Context, types.RelayFormatOpenAI, chat.info, nil, nil)
	job := gjson.Parse(receive(t, received).Body)
	assert.NotContains(t, job.Raw, redactEmail)
	assert.NotContains(t, job.Raw, "OddField")
	assert.Contains(t, job.Get("request.body.messages.0.content").Str, "{{NR_EMAIL_")
	assert.Contains(t, job.Get("response.body.choices.0.message.content").Str, "{{NR_EMAIL_")
}

func TestNewRouterRedactSSESplitPoints(t *testing.T) {
	setupNewRouterRedact(t)
	for _, mode := range []string{"one write", "one write per event"} {
		t.Run(mode, func(t *testing.T) {
			chat := redactedChat(t, 5, 9, redactEmail)
			require.Regexp(t, `^\{\{NR_EMAIL_[a-f0-9]{16}\}\}$`, chat.text)
			chat.Writer.Header().Set("Content-Type", "text/event-stream")
			chunks := []string{chatChunk("前缀 ", "")}
			for split := 1; split < len(chat.text); split++ {
				chunks = append(chunks, chatChunk(chat.text[:split], ""), chatChunk(chat.text[split:]+" ", ""))
			}
			for _, char := range chat.text {
				chunks = append(chunks, chatChunk(string(char), ""))
			}
			chunks = append(chunks, chatChunk("", "stop"), "data: [DONE]\n\n")
			if mode == "one write" {
				chunks = []string{strings.Join(chunks, "")}
			}
			for _, chunk := range chunks {
				written, err := chat.Writer.Write([]byte(chunk))
				require.NoError(t, err)
				require.Equal(t, len(chunk), written)
			}
			chat.finish()
			stream := chat.recorder.Body.String()
			assert.Equal(t, "前缀 "+strings.Repeat(redactEmail+" ", len(chat.text)-1)+redactEmail, chatText(stream))
			assert.True(t, strings.HasSuffix(stream, "data: [DONE]\n\n"))
			capture := planOf(chat.Context).response
			require.NotNil(t, capture)
			assert.Equal(t, "前缀 "+strings.Repeat(chat.text+" ", len(chat.text)-1)+chat.text, chatText(string(capture.kept)))
			assert.NotContains(t, string(capture.kept), redactEmail)
		})
	}
}

func redactedHeldChat(t *testing.T) maskedChat {
	t.Helper()
	setupNewRouterRedact(t)
	setupReplyPlugins(t, `[
		{"id":"nr","name":"Privacy","plugin":"newrouter-redact","enabled":true,"global":true,"config":{"model":"off","categories":["email"]}},
		{"id":"hold","name":"Hold","plugin":"rp-reply","enabled":true,"global":true,"config":{"hold":4,"passOn":"PASS"}},
		{"id":"observer","name":"Observer","plugin":"nr-observer","enabled":true,"global":true,"config":{}}
	]`)
	chat := redactedChat(t, 5, 9, redactEmail)
	require.Contains(t, chat.text, "{{NR_EMAIL_")
	chat.Writer.Header().Set("Content-Type", "text/event-stream")
	return chat
}

func TestNewRouterRedactPassReleasesOtherChoice(t *testing.T) {
	chat := redactedHeldChat(t)
	pass := `data: {"choices":[{"index":1,"delta":{"content":"PASS"}}]}` + "\n\n"
	_, err := chat.Writer.WriteString(chatChunk("hello "+chat.text, "") + pass + chatChunk(" end", "") + "data: [DONE]\n\n")
	require.NoError(t, err)
	chat.finish()
	check := func(stream, expected string) {
		t.Helper()
		events := sseData(stream)
		require.NotEmpty(t, events)
		require.Equal(t, "[DONE]", events[len(events)-1])
		choices := map[int64]string{}
		for _, data := range events[:len(events)-1] {
			for _, choice := range gjson.Get(data, "choices").Array() {
				choices[choice.Get("index").Int()] += choice.Get("delta.content").Str
			}
		}
		assert.Equal(t, map[int64]string{0: "hello " + expected + " end", 1: "PASS"}, choices)
	}
	check(chat.recorder.Body.String(), redactEmail)
	check(string(planOf(chat.Context).response.kept), chat.text)
}

func TestNewRouterRedactHeldTailAtEOF(t *testing.T) {
	for _, ending := range []string{"complete event", "unterminated event"} {
		t.Run(ending, func(t *testing.T) {
			chat := redactedHeldChat(t)
			shortTail := chat.text[:2]
			last := chatChunk(chat.text+shortTail, "")
			if ending == "unterminated event" {
				last = strings.TrimSuffix(last, "\n\n")
			}
			_, err := chat.Writer.WriteString(last)
			require.NoError(t, err)
			chat.finish()
			assert.Equal(t, redactEmail+shortTail, chatText(chat.recorder.Body.String()))
			assert.Equal(t, chat.text+shortTail, chatText(string(planOf(chat.Context).response.kept)))
		})
	}
}

func TestNewRouterRedactInterleavedSSE(t *testing.T) {
	setupNewRouterRedact(t)
	chat := redactedChat(t, 5, 9, redactEmail+" "+redactWord)
	email, word, found := strings.Cut(chat.text, " ")
	require.True(t, found)
	chat.Writer.Header().Set("Content-Type", "text/event-stream")
	write := func(chunk string) {
		_, err := chat.Writer.WriteString(chunk)
		require.NoError(t, err)
		chat.Writer.Flush()
	}
	tool := func(index int, delta string) {
		write(fmt.Sprintf("data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":%d,\"function\":{\"arguments\":%q}}]}}]}\n\n", index, delta))
	}
	first := chatChunk("答复 "+email[:1], "")
	write(first[:8])
	write(first[8:])
	write(": keep-alive\n\n")
	tool(0, `{"value":"`+word[:9])
	tool(1, `{"value":"`+email[:4])
	write(chatChunk(email[1:]+"。", ""))
	tool(0, word[9:]+`"}`)
	tool(1, email[4:]+`"}`)
	write(chatChunk("", "tool_calls"))
	write("data: [DONE]\n\n")
	chat.finish()
	stream := chat.recorder.Body.String()
	assert.Contains(t, stream, ": keep-alive\n\n")
	assert.Equal(t, "答复 "+redactEmail+"。", chatText(stream))
	events := sseData(stream)
	require.NotEmpty(t, events)
	assert.Equal(t, "[DONE]", events[len(events)-1])
	arguments := map[int64]string{}
	for _, payload := range events[:len(events)-1] {
		require.True(t, gjson.Valid(payload))
		for _, call := range gjson.Get(payload, "choices.0.delta.tool_calls").Array() {
			arguments[call.Get("index").Int()] += call.Get("function.arguments").Str
		}
	}
	for index, value := range []string{redactWord, redactEmail} {
		arg := arguments[int64(index)]
		require.True(t, gjson.Valid(arg), arg)
		assert.Equal(t, value, gjson.Get(arg, "value").Str)
	}
	assert.NotContains(t, string(planOf(chat.Context).response.kept), redactEmail)
	assert.NotContains(t, string(planOf(chat.Context).response.kept), "OddField")
}

func TestNewRouterRedactResponsesSocket(t *testing.T) {
	setupNewRouterRedact(t)
	ctx, _ := reportContext(t, `{"model":"gpt","input":"`+redactEmail+`"}`, time.Now())
	t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	ctx.Request.URL.Path = "/v1/responses"
	changed, _, _, apiErr := SocketIngress(ctx, types.RelayFormatOpenAIResponses)
	require.Nil(t, apiErr)
	require.True(t, changed)
	marker := gjson.GetBytes(storedBody(t, ctx), "input").Str
	require.Contains(t, marker, "{{NR_EMAIL_")
	info := replyInfo(types.RelayFormatOpenAIResponses, relayconstant.RelayModeResponses)
	var delivered strings.Builder
	socket := ResponsesSocket(ctx, info, func(message []byte) {
		delivered.WriteString(gjson.GetBytes(message, "delta").Str)
	})
	require.NotNil(t, socket)
	for _, delta := range []string{marker[:2], marker[2:10], marker[10:]} {
		socket.Event([]byte(`{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"` + delta + `"}`))
	}
	terminal := socket.Terminal([]byte(`{"type":"response.completed","response":{"id":"resp_1","output":[{"type":"message","id":"msg_1","content":[{"type":"output_text","text":"` + marker + `"}]}]}}`))
	require.Nil(t, socket.Stopped())
	assert.Equal(t, redactEmail, delivered.String())
	assert.Equal(t, redactEmail, gjson.GetBytes(terminal, "response.output.0.content.0.text").Str)
	assert.Contains(t, string(planOf(ctx).response.kept), marker)
	assert.NotContains(t, string(planOf(ctx).response.kept), redactEmail)
}

func TestNewRouterRedactLiteralBraces(t *testing.T) {
	setupNewRouterRedact(t)
	for _, terminal := range []string{"", "data: [DONE]\n\n"} {
		chat := redactedChat(t, 5, 9, redactEmail)
		chat.Writer.Header().Set("Content-Type", "text/event-stream")
		literal := "{a} {{value}} {{NR_EMAIL_0000000000000000}} " + chat.text[:11]
		for _, char := range literal {
			_, err := chat.Writer.WriteString(chatChunk(string(char), ""))
			require.NoError(t, err)
		}
		if terminal != "" {
			_, err := chat.Writer.WriteString(chatChunk("", "stop") + terminal)
			require.NoError(t, err)
		}
		chat.finish()
		assert.Equal(t, literal, chatText(chat.recorder.Body.String()))
	}
}

func TestNewRouterRedactGuardExamples(test *testing.T) {
	if os.Getenv("ASTRLINK_GUARD_DIR") == "" {
		test.Skip("ASTRLINK_GUARD_DIR is required")
	}
	setupNewRouterRedact(test)
	plugin, found := jsplugin.DefaultRegistry.Generation().Get("newrouter-redact")
	require.True(test, found)
	categories := gjson.GetBytes(plugin.Meta.ConfigSchemaJSON(), "properties.categories.items.enum")
	require.True(test, categories.IsArray())
	for _, profile := range []struct{ name, config string }{
		{"default", `{}`},
		{"extended", `{"modelThreshold":0.50,"sessionMemory":true,"preserveKeyFormat":true,"categories":` + categories.Raw + `}`},
	} {
		test.Run(profile.name, func(test *testing.T) {
			config, err := plugin.ValidateConfig([]byte(profile.config))
			require.NoError(test, err)
			setInstances(test, `[{"id":"nr","name":"Privacy","plugin":"newrouter-redact","enabled":true,"global":true,"config":`+string(config)+`}]`)
			checkGuardExamples(test, profile.name == "extended")
			checkGuardBoundaries(test)
			checkMarkerVariants(test)
		})
	}
}

func checkGuardBoundaries(test *testing.T) {
	test.Helper()
	for _, sample := range []string{
		`token = os.environ["APP_TOKEN"]`, "const token = config?.token;", "const token = readToken(options);", "token: ~",
		"https://docs.alder-demo.net/guides/2026-12-introduction-to-react", "请跟小组确认材料。", "请让小区处理通知。",
		"v" + "13955" + "550421", "<usage>12004789 tokens left</usage>", "user_id=" + "13955" + "550408",
		"npm install ui-lib@v42", "git clone git" + "@repo.sandbox.test:team/service.git", "config token: bind=127.0.0.1:4400",
		"参考视频 BV1J9Fm7zQp3 和 av561128", "const token = request.headers.authorization;",
		"import { encode } from 'stream-token-kit';", "go get code.sandbox.test/fixture/module@v1.7.2",
		"see src/credentials.ts:L23-L68", "token-helper==3.4.2", "pids: 14001, 14002, 14811, 14829",
		"auth_token= HOST=localhost:3100", "invoice #" + "13955" + "550410", "duration_ms=" + "13955" + "550411",
		"born on April 31, " + "1989", "passport: config2", "published 11/12/" + "2015", "paid last week",
		`"credential_expires": "2025-02-16T10:12:09Z"`,
	} {
		chat := sessionChat(test, 5, 9, "", sample)
		assert.Equal(test, sample, chat.text)
		assert.Equal(test, sample, sessionAnswer(chat, chat.text))
	}
	for _, sample := range []struct{ before, value, after string }{
		{"DOB: ", "03/14/" + "1991", ""},
		{"Birthday is ", "Sept. 8th, " + "1992", ", end"},
		{"She was born ", "4th Oct " + "1997", ", end"},
		{"Born on ", "March 4, " + "1988", ", end"},
		{"Date of birth: ", "13 Sep " + "1988", ", updated 2025-08-16"},
		{"誕生日は", "1990/03/" + "07", ", end"},
		{"护照号码为", "EZ" + "5138650", ", done"},
		{"NIC ", "02:84:2b:" + "0c:63:11", " online"},
		{"明早让", "阿" + "柚", "带上材料。"},
		{"明天跟", "小" + "槐", "核对一下。"},
		{"You may call me ", "Wren", " for short."},
		{"Please notify Dr. ", "Da" + "vid Gar" + "dner", "."},
		{"Call ", "+81 90-" + "5555-0147", " tomorrow."},
		{"Office ", "(310) 555-" + "0164", " ext 753"},
		{"dial ", "011 44 123 " + "5555 0197", " now"},
		{"postgres://service:", "SyntheticPass17", "@db.sandbox.test:5432/name"},
		{"token=", "BV1J9Fm7zQp3", ""},
		{"[orderId=13955" + "550424] mobile: ", "13955" + "550425", " (on call)"},
		{`"credential_expires": "2025-02-16T10:12:09Z", mobile: `, "13955" + "550436", ""},
		{"access_token= PORT=4100 access_token=", "Fjord" + "735145PiNe", " retries=3"},
		{`const apiKey: string = "`, "Fixture" + "1358Arch", `";`},
		{"Pack vector@3x.webp and notify ", "notice" + "@dept.sandbox.org", " before upload."},
		{"Saved reports/batch3/", "export3" + "@dept.sandbox.org", ".pdf for approval"},
		{"https://gateway.demo.test/v2?access_token=", "Ballad%26" + "tulip51D", "&page=2&locale=zh#section"},
		{"https://app.sparrow-demo.net/view?token=", "cF7wNQ3Xf8Sw" + "aT12dL0p", "&lang=zh"},
		{"https://example.org/get?token=", "Rivulet23" + "Sample9Weave", "&page=2"},
	} {
		text := sample.before + sample.value + sample.after
		chat := sessionChat(test, 5, 9, "", text)
		masked, found := strings.CutPrefix(chat.text, sample.before)
		assert.True(test, found)
		masked, found = strings.CutSuffix(masked, sample.after)
		assert.True(test, found)
		entry, registered := planOf(chat.Context).restoreValues[masked]
		assert.True(test, registered, "missing exact replacement for %q", text)
		assert.Equal(test, sample.value, entry.value)
		assert.Equal(test, text, sessionAnswer(chat, chat.text))
	}
}

func checkGuardExamples(test *testing.T, preserve bool) {
	session := "guard-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	for _, sample := range []string{"api_key=YOUR_API_KEY_HERE", "token=null", "token=$" + "{API_TOKEN}", "authorization=false", "const token = readToken();", "icon@2x.png logo@3x.webp"} {
		chat := sessionChat(test, 5, 9, session, sample)
		assert.Equal(test, sample, chat.text)
		assert.Equal(test, sample, sessionAnswer(chat, chat.text))
	}
	for _, sample := range []string{"SSN: 382-68-" + "5072", "SSN: 38168" + "5072", "DOB: 1983-12-27", "Serial number: C0F9A7BX4", "https://example.org/token/aV79cyXqHh1n" + "DiW6e3BmprTN"} {
		chat := sessionChat(test, 5, 9, session, sample)
		prefix := sample[:strings.LastIndexAny(sample, " /")+1]
		masked, found := strings.CutPrefix(chat.text, prefix)
		assert.True(test, found)
		if preserve && strings.HasPrefix(sample, "https://") {
			assert.Len(test, chat.text, len(sample))
			assert.NotEqual(test, sample, chat.text)
		} else {
			assert.Regexp(test, `^\{\{NR_[A-Z_]+_[a-f0-9]{16}\}\}$`, masked)
		}
		assert.Equal(test, sample, sessionAnswer(chat, chat.text))
	}
}

func TestNewRouterRedactMarkerVariants(test *testing.T) {
	setupNewRouterRedact(test)
	checkMarkerVariants(test)
}

func checkMarkerVariants(test *testing.T) {
	whole := redactedChat(test, 5, 9, redactEmail)
	marker := whole.text
	digest := strings.TrimSuffix(strings.TrimPrefix(marker, "{{NR_EMAIL_"), "}}")
	changed := "{{ nr\\_email\\_ " + strings.ToUpper(digest) + " }}"
	other := strings.Replace(marker, "EMAIL", "PHONE", 1)
	short := "{{NR_EMAIL_" + digest[:15] + "}}"
	unfinished := marker[:len(marker)-1]
	core := marker[2 : len(marker)-2]
	variants := []string{marker, strings.ToLower(marker), "{{ " + core + " }}", changed, "{" + core + "}",
		`\{\{` + core + `\}\}`, "%7B%7b" + core + "%7D%7d", "&#123;&#123;" + core + "&#125;&#125;", core}
	invalid := strings.Join([]string{other, short, unfinished, core + "a", "{" + core, "{{" + core}, " ")
	text := invalid + " / " + strings.Join(variants, " / ")
	want := invalid + strings.Repeat(" / "+redactEmail, len(variants))
	assert.Equal(test, want, sessionAnswer(whole, text))
	stream := redactedChat(test, 5, 9, redactEmail)
	stream.Writer.Header().Set("Content-Type", "text/event-stream")
	for _, letter := range text {
		_, err := stream.Writer.WriteString(chatChunk(string(letter), ""))
		require.NoError(test, err)
	}
	_, err := stream.Writer.WriteString("data: [DONE]\n\n")
	require.NoError(test, err)
	stream.finish()
	assert.Equal(test, want, chatText(stream.recorder.Body.String()))
}

func TestNewRouterRedactStreamStop(t *testing.T) {
	setupNewRouterRedact(t)
	setupReplyPlugins(t, `[
		{"id":"nr","name":"Privacy","plugin":"newrouter-redact","enabled":true,"global":true,"config":{"model":"off"}},
		{"id":"policy","name":"Policy","plugin":"rp-reply","enabled":true,"global":true,"config":{"stop":"forbidden"}},
		{"id":"observer","name":"Observer","plugin":"nr-observer","enabled":true,"global":true,"config":{}}
	]`)
	blocked := "forbidden " + strings.Repeat("x", replyCallUnits)
	chat := redactedChat(t, 5, 9, redactEmail)
	chat.Writer.Header().Set("Content-Type", "text/event-stream")
	_, err := chat.Writer.WriteString(chatChunk(chat.text, "") + chatChunk(blocked, ""))
	require.NoError(t, err)
	chat.finish()
	assert.Equal(t, redactEmail, chatText(chat.recorder.Body.String()))
	saved := string(planOf(chat.Context).response.kept)
	assert.NotContains(t, saved, redactEmail)
	assert.Contains(t, saved, chat.text)
	assert.Contains(t, saved, "reply.blocked")
	assert.NotContains(t, saved, blocked)

	session := newRealtimeSession(t)
	patched, dropped := session.ClientEvent("session.update", []byte(`{"type":"session.update","session":{"instructions":"`+redactEmail+`"}}`))
	require.False(t, dropped)
	marker := gjson.GetBytes(patched, "session.instructions").Str
	require.Contains(t, marker, "{{NR_EMAIL_")
	session.ServerEvent("response.created", []byte(`{"type":"response.created","response":{"id":"resp_1"}}`), nil, 0)
	for _, delta := range []string{marker, blocked} {
		session.ServerEvent("response.text.delta", realtimeDelta("response.text.delta", delta), nil, 0)
	}
	capture := session.responses["resp_1"].capture
	session.ServerEvent("response.done", realtimeDone(gin.H{"type": "text", "text": marker + blocked}), nil, 0)
	require.Len(t, session.client, 4)
	assert.Equal(t, redactEmail, gjson.Get(session.client[3], "response.output.0.content.0.text").Str)
	assert.NotContains(t, string(capture.kept), redactEmail)
	assert.Contains(t, string(capture.kept), marker)
	assert.Contains(t, string(capture.kept), "reply.blocked")
	assert.Contains(t, string(capture.kept), "response.done")
	assert.NotContains(t, string(capture.kept), blocked)
	session.Close(newInfo())
}

func TestNewRouterRedactAstrLinkGuard(t *testing.T) {
	if os.Getenv("ASTRLINK_GUARD_DIR") == "" {
		t.Skip("set ASTRLINK_GUARD_DIR to a local AstrLink Guard model")
	}
	setupNewRouterRedact(t)
	setInstances(t, `[{"id":"nr","name":"Privacy","plugin":"newrouter-redact","enabled":true,"global":true,"config":{"categories":[],"model":"required","modelCategories":["email"],"words":["CobaltHill"]}}]`)
	text := "My personal email address is " + redactEmail + ". My project name is CobaltHill."
	chat := redactedChat(t, 5, 9, text)
	require.Contains(t, chat.text, "{{NR_EMAIL_")
	require.Contains(t, chat.text, "{{NR_TERM_")
	assert.NotContains(t, chat.text, "CobaltHill")
	writeAnswer(chat.Context, chatAnswer(chat.text))
	chat.finish()
	assert.Equal(t, text, gjson.Get(chat.recorder.Body.String(), "choices.0.message.content").Str)
	before := GetRedactionStats()
	repeated := redactedChat(t, 5, 9, text)
	assert.Equal(t, text, sessionAnswer(repeated, repeated.text))
	after := GetRedactionStats()
	assert.Equal(t, before.GuardHits+1, after.GuardHits)
	assert.Equal(t, before.GuardEvaluated, after.GuardEvaluated)
}

func TestNewRouterRedactRealtime(t *testing.T) {
	server, received := newService(t)
	setupNewRouterRedact(t, server.URL)
	session := newRealtimeSession(t)
	require.NotNil(t, session.Realtime)
	patched, dropped := session.ClientEvent("session.update", []byte(`{"type":"session.update","session":{"instructions":"`+redactEmail+`"}}`))
	require.False(t, dropped)
	marker := gjson.GetBytes(patched, "session.instructions").Str
	require.Contains(t, marker, "{{NR_EMAIL_")
	session.ServerEvent("response.created", []byte(`{"type":"response.created","response":{"id":"resp_1"}}`), nil, 0)
	for _, delta := range []string{marker[:3], marker[3:]} {
		session.ServerEvent("response.text.delta", realtimeDelta("response.text.delta", delta), nil, 0)
	}
	capture := session.responses["resp_1"].capture
	session.ServerEvent("response.done", realtimeDone(gin.H{"type": "text", "text": marker}), nil, 0)
	require.NotEmpty(t, session.client)
	var delivered strings.Builder
	for _, event := range session.client {
		delivered.WriteString(gjson.Get(event, "delta").Str)
	}
	assert.Equal(t, redactEmail, delivered.String())
	assert.Equal(t, redactEmail, gjson.Get(session.client[len(session.client)-1], "response.output.0.content.0.text").Str)
	assert.Contains(t, string(capture.kept), marker)
	assert.NotContains(t, string(capture.kept), redactEmail)
	session.Close(newInfo())
	job := gjson.Parse(receive(t, received).Body)
	assert.NotContains(t, job.Raw, redactEmail)
	assert.Contains(t, job.Raw, marker)
}
