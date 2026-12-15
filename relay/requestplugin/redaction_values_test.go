package requestplugin

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"new-router/relaykit/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const shapedSample = "sk-" + "proj-" + "Blue77Sky_Cloud22Green"

func TestNewRouterRedactKeyFormatDefaults(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":false`)
	ordinary := sessionChat(test, 5, 9, "", shapedSample)
	require.Regexp(test, `^\{\{NR_API_KEY_[a-f0-9]{16}\}\}$`, ordinary.text)
	assert.Equal(test, shapedSample, sessionAnswer(ordinary, ordinary.text))
	configureSessionTest(test, "main", `"preserveKeyFormat":true`)
	for _, value := range []string{"sk-abc12", "Blue77Sky+Cloud22Green", "BlueSkyCloudGreenYellow", strings.Repeat("A1", 64)} {
		chat := sessionChat(test, 5, 9, "", "Bearer "+value)
		assert.Regexp(test, `^Bearer \{\{NR_API_KEY_[a-f0-9]{16}\}\}$`, chat.text)
		assert.Equal(test, "Bearer "+value, sessionAnswer(chat, chat.text))
	}
}

func TestNewRouterRedactShortKeyFormat(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"preserveKeyFormat":true`)
	for _, value := range []string{"Blue77Sky", "sk-abc123", "Sky82Mix"} {
		chat := sessionChat(test, 5, 9, "", "Bearer "+value)
		shape := strings.TrimPrefix(chat.text, "Bearer ")
		require.Len(test, shape, len(value))
		require.NotEqual(test, value, shape)
		assert.Equal(test, value, sessionAnswer(chat, shape))
	}
}

func TestNewRouterRedactKeyFormatJSON(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"preserveKeyFormat":true`)
	input := `{"api_key":"` + shapedSample + `","label":"` + redactEmail + `"}`
	chat := sessionChat(test, 5, 9, "", input)
	require.True(test, gjson.Valid(chat.text))
	shape := gjson.Get(chat.text, "api_key").Str
	require.Regexp(test, `^sk-proj-[A-Z][a-z]{3}[0-9]{2}[A-Z][a-z]{2}_[A-Z][a-z]{4}[0-9]{2}[A-Z][a-z]{4}$`, shape)
	require.NotEqual(test, shapedSample, shape)
	require.Contains(test, gjson.Get(chat.text, "label").Str, "{{NR_EMAIL_")
	answer := `{"choices":[{"message":{"role":"assistant","content":` + strconv.Quote("🔎 "+shape+" / "+shape) + `,"tool_calls":[{"id":"` + shape + `","type":"function","function":{"name":"save","arguments":` + strconv.Quote(chat.text) + `}}]}}]}`
	writeAnswer(chat.Context, answer)
	chat.finish()
	message := gjson.Get(chat.recorder.Body.String(), "choices.0.message")
	assert.Equal(test, "🔎 "+shapedSample+" / "+shapedSample, message.Get("content").Str)
	assert.Equal(test, shape, message.Get("tool_calls.0.id").Str)
	assert.JSONEq(test, input, message.Get("tool_calls.0.function.arguments").Str)
}

func TestNewRouterRedactKeyFormatSession(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"sessionMemory":true,"preserveKeyFormat":true`)
	session := test.Name() + strconv.FormatInt(time.Now().UnixNano(), 36)
	const value = "Orange12Blue34Violet"
	first := sessionChat(test, 5, 9, session, "Bearer "+value)
	shape := strings.TrimPrefix(first.text, "Bearer ")
	require.NotEqual(test, value, shape)
	require.Len(test, shape, len(value))
	assert.Equal(test, value, sessionAnswer(first, shape))
	previous := sessionChat(test, 5, 9, session, "continue")
	assert.Equal(test, value, sessionAnswer(previous, shape))
	repeated := sessionChat(test, 5, 9, session, "🔎 "+value+" / "+shape)
	assert.Equal(test, "🔎 "+shape+" / "+shape, repeated.text)
	assert.Equal(test, "🔎 "+value+" / "+value, sessionAnswer(repeated, repeated.text))
	for _, other := range []struct {
		user, token int
		session     string
	}{{6, 9, session}, {5, 10, session}, {5, 9, session + "other"}, {5, 9, ""}} {
		chat := sessionChat(test, other.user, other.token, other.session, "Bearer "+value)
		different := strings.TrimPrefix(chat.text, "Bearer ")
		assert.NotEqual(test, shape, different)
		assert.Equal(test, shape+" "+value, sessionAnswer(chat, shape+" "+different))
	}
}

func TestNewRouterRedactKeyFormatEgress(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"preserveKeyFormat":true`)
	foreign := sessionChat(test, 6, 9, "", shapedSample)
	require.NotEqual(test, shapedSample, foreign.text)
	sessionAnswer(foreign, "ok")
	for _, value := range []string{foreign.text, shapedSample, foreign.text[:16] + "Xy90YellowSun"} {
		chat := sessionChat(test, 5, 9, "", shapedSample)
		require.NotEqual(test, chat.text, value)
		payload := `{"model":"gpt","messages":[{"role":"user","content":` + strconv.Quote("🔎 "+chat.text+" "+value) + `}]}`
		apiErr := Egress(chat.Context, chat.info, []byte(payload))
		require.NotNil(test, apiErr)
		assert.Equal(test, types.ErrorCodeRequestRejected, apiErr.GetErrorCode())
		last := chat.info.RequestPluginRecord[len(chat.info.RequestPluginRecord)-1]
		require.NotNil(test, last.Rejected)
		assert.Equal(test, "redaction_residual", last.Rejected.Code)
		chat.finish()
	}
}

func TestNewRouterRedactKeyFormatSSE(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"preserveKeyFormat":true`)
	chat := sessionChat(test, 5, 9, "", shapedSample+" "+redactEmail)
	shape, email, found := strings.Cut(chat.text, " ")
	require.True(test, found)
	require.Len(test, shape, len(shapedSample))
	require.NotEqual(test, shapedSample, shape)
	unmatched := shape[:len(shape)-1] + "!"
	tail := shape[:len(shape)-2]
	stream := "前缀 " + shape + " / " + email + " / " + unmatched + " / " + shape + " / " + tail
	chat.Writer.Header().Set("Content-Type", "text/event-stream")
	for _, character := range stream {
		_, err := chat.Writer.WriteString(chatChunk(string(character), ""))
		require.NoError(test, err)
	}
	_, err := chat.Writer.WriteString(chatChunk("", "stop") + "data: [DONE]\n\n")
	require.NoError(test, err)
	chat.finish()
	assert.Equal(test, "前缀 "+shapedSample+" / "+redactEmail+" / "+unmatched+" / "+shapedSample+" / "+tail, chatText(chat.recorder.Body.String()))
	assert.True(test, strings.HasSuffix(chat.recorder.Body.String(), "data: [DONE]\n\n"))
}

func TestNewRouterRedactKeyFormatInterleavedChoices(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"preserveKeyFormat":true`)
	other := "sk-" + "proj-" + "Purple44River_Orange97"
	chat := sessionChat(test, 5, 9, "", shapedSample+" "+other)
	left, right, found := strings.Cut(chat.text, " ")
	require.True(test, found)
	require.NotEqual(test, shapedSample, left)
	require.NotEqual(test, other, right)
	chat.Writer.Header().Set("Content-Type", "text/event-stream")
	for index := range max(len(left), len(right)) {
		for lane, text := range []string{left, right} {
			if index >= len(text) {
				continue
			}
			delta := `data: {"choices":[{"index":` + strconv.Itoa(lane) + `,"delta":{"content":` + strconv.Quote(text[index:index+1]) + `}}]}`
			_, err := chat.Writer.WriteString(delta + "\n\n")
			require.NoError(test, err)
		}
	}
	_, err := chat.Writer.WriteString("data: [DONE]\n\n")
	require.NoError(test, err)
	chat.finish()
	choices := map[int64]string{}
	for _, event := range sseData(chat.recorder.Body.String()) {
		for _, choice := range gjson.Get(event, "choices").Array() {
			choices[choice.Get("index").Int()] += choice.Get("delta.content").Str
		}
	}
	assert.Equal(test, map[int64]string{0: shapedSample, 1: other}, choices)
}

func TestNewRouterRedactKeyFormatSinglePass(test *testing.T) {
	setupNewRouterRedact(test)
	configureSessionTest(test, "main", `"preserveKeyFormat":true`)
	first := sessionChat(test, 5, 9, "", shapedSample)
	shape := first.text
	sessionAnswer(first, "ok")
	assert.Equal(test, shape, sessionAnswer(sessionChat(test, 5, 9, "", "continue"), shape))
	combined := sessionChat(test, 5, 9, "", shape+" "+shapedSample)
	second, stable, found := strings.Cut(combined.text, " ")
	require.True(test, found)
	require.Equal(test, shape, stable)
	require.NotEqual(test, shape, second)
	assert.Equal(test, shape+" "+shapedSample, sessionAnswer(combined, combined.text))
}

func TestNewRouterRedactKeyFormatMixedInstances(test *testing.T) {
	setupNewRouterRedact(test)
	setInstances(test, `[
		{"id":"first","name":"Shaped","plugin":"newrouter-redact","enabled":true,"global":true,"config":{"model":"off","preserveKeyFormat":true}},
		{"id":"second","name":"Standard","plugin":"newrouter-redact","enabled":true,"global":true,"config":{"model":"off"}}
	]`)
	chat := sessionChat(test, 5, 9, "", shapedSample)
	assert.True(test, strings.HasPrefix(chat.text, "sk-proj-"))
	assert.Len(test, chat.text, len(shapedSample))
	assert.NotEqual(test, shapedSample, chat.text)
	assert.Equal(test, shapedSample, sessionAnswer(chat, chat.text))
}

func TestNewRouterRedactKeyFormatModelCategory(test *testing.T) {
	const value = "DEADBEEF.12345678.abcdef01"
	pending := make(map[string]placeholderEntry)
	marker, err := stagePlaceholder("COMMON_SECRET", value, "synthetic", "", pending, true)
	require.NoError(test, err)
	require.Regexp(test, `^[A-F]{8}\.[0-9]{8}\.[a-f]{6}[0-9]{2}$`, marker)
	require.NotEqual(test, value, marker)
	plan := &Plan{}
	require.NoError(test, plan.commitPlaceholders(pending, Call{}))
	restore := replyRestorer{plan: plan}
	assert.Equal(test, value, restore.text(marker, false))
}
