package plugins_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"new-router/pkg/jsplugin"
)

func TestNewRouterRedactDefaultRequiresLocalModel(t *testing.T) {
	plugin, found := jsplugin.DefaultRegistry.Generation().Get("newrouter-redact")
	require.True(t, found)
	validated, err := plugin.ValidateConfig(json.RawMessage(`{}`))
	require.NoError(t, err)
	var config map[string]any
	require.NoError(t, json.Unmarshal(validated, &config))
	assert.Equal(t, "required", config["model"])
}

func TestNewRouterRedactReusesRequestPlaceholder(t *testing.T) {
	const sensitive = "jane@example.org"
	body := `{"model":"gpt","messages":[{"role":"user","content":"Use ` + sensitive + ` twice: ` + sensitive + `."}]}`
	result := dryRunBuiltIn(t, "newrouter-redact", map[string]any{
		"model":      "off",
		"categories": []string{"email"},
	}, body)
	require.Nil(t, result.Rejected)
	redacted := gjson.GetBytes(result.Body, "messages.0.content").String()
	assert.NotContains(t, redacted, sensitive)
	markers := regexp.MustCompile(`\{\{NR_EMAIL_[0-9a-f]{16}\}\}`).FindAllString(redacted, -1)
	require.Len(t, markers, 2)
	assert.Equal(t, markers[0], markers[1])
}

func TestNewRouterRedactScansStructuredToolArguments(t *testing.T) {
	longNumber := strings.Join([]string{"1234567890", "123456789"}, "")
	body := `{"model":"gpt","messages":[{"role":"assistant","tool_calls":[{"id":"call-a","type":"function","function":{"name":"lookup","arguments":"{\"note\":\"CobaltHill\",\"account\":` + longNumber + `}"}}]}]}`
	result := dryRunBuiltIn(t, "newrouter-redact", map[string]any{
		"model":      "off",
		"categories": []string{},
		"words":      []string{"CobaltHill", longNumber},
	}, body)
	require.Nil(t, result.Rejected)
	arguments := gjson.GetBytes(result.Body, "messages.0.tool_calls.0.function.arguments").String()
	assert.NotContains(t, arguments, "CobaltHill")
	assert.Equal(t, longNumber, gjson.Get(arguments, "account").Raw)
	assert.Regexp(t, regexp.MustCompile(`\{\{NR_TERM_[0-9a-f]{16}\}\}`), arguments)
}

func TestNewRouterRedactWarnLeavesTextUnchanged(t *testing.T) {
	const body = `{"model":"gpt","messages":[{"role":"user","content":"Contact jane@example.org"}]}`
	result := dryRunBuiltIn(t, "newrouter-redact", map[string]any{
		"model":      "off",
		"categories": []string{"email"},
		"actions":    []map[string]string{{"category": "email", "action": "warn"}},
	}, body)
	require.Nil(t, result.Rejected)
	assert.Contains(t, gjson.GetBytes(result.Body, "messages.0.content").String(), "jane@example.org")
}

func TestNewRouterRedactProtocolFields(t *testing.T) {
	for _, sample := range []struct {
		format, path, body string
		masked, unchanged  []string
	}{
		{
			"openai", "/v1/chat/completions", `{
			"model":"CobaltHill", "messages":[{"role":"user","content":[{"type":"text","text":"CobaltHill"},{"type":"image_url","image_url":{"url":"https://example.org/CobaltHill"}}]}],
			"tools":[{"type":"function","function":{"name":"CobaltHill","description":"CobaltHill","parameters":{"type":"object","properties":{"CobaltHill":{"type":"string","description":"CobaltHill","enum":["CobaltHill"]}},"required":["CobaltHill"]}}}],
			"response_format":{"type":"json_schema","json_schema":{"name":"CobaltHill","schema":{"const":"CobaltHill"}}}}`,
			[]string{"messages.0.content.0.text", "tools.0.function.description", "tools.0.function.parameters.properties.CobaltHill.description"},
			[]string{"model", "messages.0.content.1.image_url.url", "tools.0.function.name", "tools.0.function.parameters.properties.CobaltHill.enum.0", "tools.0.function.parameters.required.0", "response_format.json_schema"},
		},
		{
			"openai_responses", "/v1/responses", `{"model":"gpt","instructions":"CobaltHill","input":[
			{"type":"reasoning","encrypted_content":"CobaltHill","summary":[{"type":"summary_text","text":"CobaltHill"}]},
			{"type":"function_call","name":"CobaltHill","call_id":"CobaltHill","arguments":"{\"name\":\"CobaltHill\",\"password\":\"forest\"}"},
			{"type":"function_call_output","call_id":"CobaltHill","output":"CobaltHill"}]}`,
			[]string{"instructions", "input.1.arguments", "input.2.output"}, []string{"input.0", "input.1.name", "input.1.call_id", "input.2.call_id"},
		},
		{
			"claude", "/v1/messages", `{"model":"claude","system":"CobaltHill","messages":[{"role":"assistant","content":[
			{"type":"thinking","signature":"CobaltHill","thinking":"CobaltHill"},
			{"type":"tool_use","id":"CobaltHill","name":"CobaltHill","input":{"child":{"name":"CobaltHill","type":"CobaltHill","password":"forest"}}}]}]}`,
			[]string{"system", "messages.0.content.1.input.child.name", "messages.0.content.1.input.child.type", "messages.0.content.1.input.child.password"},
			[]string{"messages.0.content.0", "messages.0.content.1.id", "messages.0.content.1.name"},
		},
		{
			"gemini", "/v1beta/models/gemini:generateContent", `{"systemInstruction":{"parts":[{"text":"CobaltHill"}]},"contents":[{"role":"model","parts":[
			{"thought":true,"text":"CobaltHill","thoughtSignature":"CobaltHill","functionCall":{"name":"CobaltHill","args":{"name":"CobaltHill","id":"CobaltHill"}}},
			{"functionResponse":{"name":"CobaltHill","response":{"name":"CobaltHill"}}}]}]}`,
			[]string{"systemInstruction.parts.0.text", "contents.0.parts.0.functionCall.args.name", "contents.0.parts.0.functionCall.args.id", "contents.0.parts.1.functionResponse.response.name"},
			[]string{"contents.0.parts.0.text", "contents.0.parts.0.thoughtSignature", "contents.0.parts.0.functionCall.name", "contents.0.parts.1.functionResponse.name"},
		},
	} {
		t.Run(sample.format, func(t *testing.T) {
			config := map[string]any{"model": "off", "words": []string{"CobaltHill"}}
			result := dryRunBuiltInAs(t, "newrouter-redact", sample.format, sample.path, config, sample.body)
			require.Nil(t, result.Rejected)
			for _, field := range sample.masked {
				value := gjson.GetBytes(result.Body, field).String()
				assert.Contains(t, value, "{{NR_", field)
				assert.NotContains(t, value, "CobaltHill", field)
				assert.NotContains(t, value, "forest", field)
			}
			for _, field := range sample.unchanged {
				assert.Equal(t, gjson.Get(sample.body, field).Raw, gjson.GetBytes(result.Body, field).Raw, field)
			}
		})
	}
}

func TestNewRouterRedactModelAndRules(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("newrouter-redact")
	require.True(t, ok)
	marker := "{{NR_TERM_" + strings.Repeat("b", 16) + "}}"
	body := `{"messages":[{"role":"user","content":"` + marker + ` Ada CobaltHill"}]}`
	request := jsplugin.TransformRequest{Body: json.RawMessage(body)}
	transform := jsplugin.TransformContext{Stage: "ingress", Config: json.RawMessage(`{"words":["CobaltHill"]}`)}
	result, err := plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	require.Equal(t, "astrlink_unavailable", result.Code)

	transform.Placeholder = func(kind, value string) (string, error) {
		return "{{NR_" + kind + "_" + strings.Repeat("a", 16) + "}}", nil
	}
	transform.Config = json.RawMessage(`{"model":"auto","words":["CobaltHill"]}`)
	result, err = plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	assert.Contains(t, result.Notice["en"], "not installed")
	patched, _ := applyEffects(t, body, result)
	assert.Contains(t, patched, marker+" Ada ")
	assert.NotContains(t, patched, "CobaltHill")

	transform.AstrLinkGuard = func(text string) ([]jsplugin.GuardSpan, error) {
		assert.Equal(t, " Ada CobaltHill", text)
		return []jsplugin.GuardSpan{{Label: "private_person", Start: 1, End: 4, Score: 0.95}}, nil
	}
	transform.Config = json.RawMessage(`{"words":["CobaltHill"]}`)
	result, err = plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	patched, _ = applyEffects(t, body, result)
	assert.Contains(t, patched, marker+" {{NR_PRIVATE_PERSON_")
	assert.NotContains(t, patched, "CobaltHill")
	require.Len(t, result.Findings, 2)

	transform.Config = json.RawMessage(`{"words":["Ada"],"actions":[{"category":"private_person","action":"block"}]}`)
	result, err = plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	assert.Equal(t, "sensitive_content", result.Code)
	assert.Empty(t, result.Effects)

	transform.AstrLinkGuard = func(string) ([]jsplugin.GuardSpan, error) { return nil, errors.New("model offline") }
	transform.Config = json.RawMessage(`{"model":"auto"}`)
	_, err = plugin.CallTransform(t.Context(), transform, request)
	require.Error(t, err)
}

func TestNewRouterRedactPolicyPriority(t *testing.T) {
	const body = `{"model":"gpt","messages":[{"role":"user","content":"CobaltHill"}]}`
	result := dryRunBuiltIn(t, "newrouter-redact", map[string]any{
		"model": "off", "words": []string{"CobaltHill"},
		"rules": []map[string]string{{"pattern": "CobaltHill", "action": "warn"}, {"pattern": "CobaltHill", "action": "block"}},
	}, body)
	require.NotNil(t, result.Rejected)
	assert.Equal(t, "sensitive_content", result.Rejected.Code)
	result = dryRunBuiltIn(t, "newrouter-redact", map[string]any{
		"model": "off", "words": []string{"CobaltHill"}, "allow": []string{"CobaltHill"},
	}, body)
	require.Nil(t, result.Rejected)
	assert.NotContains(t, string(result.Body), "CobaltHill")
	residual := runRequestPlugin(t, "newrouter-redact", "egress", `{"words":["CobaltHill"]}`, jsplugin.TransformRequest{Body: json.RawMessage(body)})
	assert.Equal(t, "redaction_residual", residual.Code)
}

func TestNewRouterRedactCredentialAssignments(t *testing.T) {
	const body = `{"model":"gpt","messages":[{"role":"user","signature":"opaque","content":"config: password='forest' api_key=orchard"}]}`
	result := dryRunBuiltIn(t, "newrouter-redact", map[string]any{"model": "off"}, body)
	require.Nil(t, result.Rejected)
	redacted := gjson.GetBytes(result.Body, "messages.0.content").String()
	assert.NotContains(t, redacted, "forest")
	assert.NotContains(t, redacted, "orchard")
	assert.Contains(t, redacted, "password='{{NR_PASSWORD_")
	assert.Contains(t, redacted, "api_key={{NR_API_KEY_")
	assert.Equal(t, "opaque", gjson.GetBytes(result.Body, "messages.0.signature").String())
}

func TestNewRouterRedactAttachments(t *testing.T) {
	config := map[string]any{"model": "off", "strictAttachments": true}
	result := dryRunBuiltIn(t, "newrouter-redact", config, userContent(tinyImage))
	require.NotNil(t, result.Rejected)
	assert.Equal(t, "unreadable_attachment", result.Rejected.Code)
	attachment := fileAttachment("notes.txt", "text/plain", []byte("mail team@example.org"))
	result = dryRunBuiltIn(t, "newrouter-redact", config, userContent(attachment))
	require.Nil(t, result.Rejected)
	encoded := gjson.GetBytes(result.Body, "messages.0.content.1.file.file_data").Str
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, "data:text/plain;base64,"))
	require.NoError(t, err)
	assert.Contains(t, string(decoded), "mail {{NR_EMAIL_")
	assert.NotContains(t, string(decoded), "team@example.org")
}
