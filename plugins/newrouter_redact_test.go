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
	assert.Equal(t, "Magpie 双向可逆脱敏", plugin.Meta.NameI18n["zh"])
	validated, err := plugin.ValidateConfig(json.RawMessage(`{}`))
	require.NoError(t, err)
	var config map[string]any
	require.NoError(t, json.Unmarshal(validated, &config))
	assert.Equal(t, "required", config["model"])
	assert.Equal(t, 0.8, config["modelThreshold"])
	assert.True(t, config["contextFilter"].(bool))
	for _, category := range []string{"ssn", "birthday", "serial", "passport", "iban", "mac"} {
		assert.Contains(t, config["categories"], category)
	}
	for _, category := range []string{"ipv4", "ipv6", "home", "userhost", "bucket"} {
		assert.NotContains(t, config["categories"], category)
	}
	for _, option := range []string{"sessionMemory", "preserveKeyFormat", "imageOCR"} {
		assert.Equal(t, false, config[option], option)
	}
	for _, raw := range []string{`0.5`, `0.72`, `0.99`} {
		_, err := plugin.ValidateConfig(json.RawMessage(`{"modelThreshold":` + raw + `}`))
		require.NoError(t, err)
	}
	for _, raw := range []string{`0.49`, `0.991`, `1`, `"0.8"`} {
		_, err := plugin.ValidateConfig(json.RawMessage(`{"modelThreshold":` + raw + `}`))
		require.Error(t, err)
	}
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

func TestNewRouterRedactAdditionalRules(t *testing.T) {
	for _, sample := range []struct {
		category, before, value, after, ignored string
	}{
		{"ssn", "SSN: ", "382-68-" + "5072", ",", "SSN: 000-00-0000"},
		{"ssn", "Social Security Number = ", "38168" + "5072", ",", "invoice 381685072"},
		{"birthday", "Date of birth: ", "1992-02-29", ",", "release 1992-02-29"},
		{"birthday", "DOB: ", "03/14/" + "1991", ",", "published on 03/14/1991"},
		{"birthday", "Birth date is ", "2/29/" + "2000", ",", "DOB: 02/29/1900"},
		{"birthday", "Born on ", "March 4, " + "1988", ", please verify", "published March 4, 1988"},
		{"birthday", "Date of birth: ", "4th Oct " + "1997", ",", "born on February 30, 1997"},
		{"birthday", "Birthday: ", "Sept. 8th, " + "1992", "!", "deadline Sept. 8th, 1992"},
		{"birthday", "D.O.B. ", "29-02-" + "2000", ".", "D.O.B. 29-02-1900"},
		{"birthday", "Geburtsdatum: ", "08.11." + "1982", ",", "Geburtsdatum: 31.04.1982"},
		{"birthday", "出生于", "1984 年 5 月 " + "2 日", "，", "年报 2021 年 3 月 2 日"},
		{"birthday", "誕生日は", "1990/03/" + "07", "。", "生年月日 2001/02/29"},
		{"birthday", "出生日期：", "12/31/" + "1998", "，", "DOB: 13/31/1998"},
		{"birthday", "出生日期：", "1983-12-27", "，", "生日：" + "1991-02-" + "29"},
		{"serial", "Serial Number: ", "C0F9A7BX4", ",", "Serial port 2020"},
		{"serial", "设备序列号：", "NR-2731-452", "，", "serial number: UNKNOWN"},
		{"api_key", "https://example.org/hooks/", "aV79cyXqHh1n" + "DiW6e3BmprTN", "/send", "https://example.org/v1/normal-documentation-page"},
		{"api_key", "https://example.org/docs/", "pZ63MYa7VFe" + "q1Cs5DrKW9bQ", "?v=2", "https://docs.example.org/guides/2026-12-introduction-to-react"},
		{"api_key", "https://example.org/get?token=", "Rivulet23" + "Sample9Weave", "&page=2#help", "page=2"},
		{"api_key", "/lookup?q=hello&access_token=", "sample%26part%23last==", "#details", "q=hello"},
		{"api_key", `/lookup?token="`, "mockedValue308", `"&page=3`, "page=2"},
		{"passport", "护照号码：", "EZ" + "1234567", "，", "passport_number"},
		{"iban", "IBAN ", "GB82 WEST 1234 5698 7654 32", ",", "GB81 WEST 1234 5698 7654 32"},
		{"ipv4", "host ", "192.0." + "2.42", "/24", "version 10.2.0.4"},
		{"ipv6", "https://[", "2001:db8::1", "]:443", "at 12:34:56"},
		{"mac", "nic ", "ab:cd:ef:01:23:45", "!", "ab:cd:ef:01:23"},
		{"mac", "ether ", "02:23:bd:" + "07:ed:44", ",", "ff:ff:ff:ff:ff:ff"},
		{"home", "/home/", "localtester", "/src", "/home/Shared/path"},
		{"home", `C:\Users\`, "localtester", `\src`, `C:\Users\Public\docs`},
		{"userhost", "ssh ", "dev" + "@build.internal", " -v", "tester@example.org"},
		{"userhost", "HostName=", "box.internal", "!", "computerName()"},
		{"bucket", "s3://", "company-archive", "/test", "s3://ab/test"},
		{"bucket", "https://", "project.archive", ".s3.us-west-1.amazonaws.com", "https://example.org"},
		{"zh_name", "发件人：", "欧阳" + "星河", "女士", "请给文件发通知"},
		{"zh_name", "给", "陈" + "一鸣", "发短信", "处理白名单"},
		{"zh_name", "明早让", "阿" + "柚", "带上材料。", "请让小组带上材料"},
		{"zh_name", "明天跟", "小" + "槐", "核对一下。", "请跟小程序核对"},
		{"zh_name", "大家都叫我", "小" + "沐", "。", "让小区处理通知"},
	} {
		t.Run(sample.category, func(t *testing.T) {
			text := sample.before + sample.value + sample.after + " " + sample.ignored
			quoted, err := json.Marshal(text)
			require.NoError(t, err)
			result := dryRunBuiltIn(t, "newrouter-redact", map[string]any{"model": "off", "categories": []string{sample.category}},
				`{"model":"gpt","messages":[{"role":"user","content":`+string(quoted)+`}]}`)
			require.Nil(t, result.Rejected)
			redacted := gjson.GetBytes(result.Body, "messages.0.content").String()
			assert.NotContains(t, strings.TrimSuffix(redacted, sample.after+" "+sample.ignored), sample.value)
			assert.Contains(t, redacted, sample.before+"{{NR_"+strings.ToUpper(sample.category)+"_")
			assert.Contains(t, redacted, "}}"+sample.after+" "+sample.ignored)
		})
	}
}

func TestNewRouterRedactPersonalDefaults(test *testing.T) {
	redact := func(input string, config map[string]any) string {
		test.Helper()
		encoded, err := json.Marshal(input)
		require.NoError(test, err)
		body := `{"messages":[{"content":` + string(encoded) + `}]}`
		result := dryRunBuiltIn(test, "newrouter-redact", config, body)
		require.Nil(test, result.Rejected)
		require.Nil(test, result.Failed)
		return gjson.GetBytes(result.Body, "messages.0.content").Str
	}
	defaults := map[string]any{"model": "off"}
	emailOnly := map[string]any{"model": "off", "categories": []string{"email"}}
	for _, sample := range []struct{ category, before, value, after string }{
		{"passport", "Passport No: ", "K" + "52681473", ", ok"},
		{"passport", "护照号是", "EJ" + "5030987", "。"},
		{"passport", `{"passport_number":"`, "EV" + "2084796", `"}`},
		{"passport", "Reisepassnummer: ", "R" + "53816402", ""},
		{"passport", "パスポート番号は", "TY" + "5079812", "。"},
		{"iban", "IBAN ", "GB82" + " WEST 1234 5698 7654 32", ""},
		{"mac", "NIC ", "02:84:2b:" + "0c:63:11", " online"},
		{"mac", "MAC: ", "02:84:22:" + "03:63:11", " online"},
	} {
		input := sample.before + sample.value + sample.after
		pattern := "^" + regexp.QuoteMeta(sample.before) + `\{\{NR_` + strings.ToUpper(sample.category) + `_[a-f0-9]{16}\}\}` + regexp.QuoteMeta(sample.after) + "$"
		assert.Regexp(test, pattern, redact(input, defaults))
		assert.Equal(test, input, redact(input, emailOnly))
	}
	for _, plain := range []string{"version 2026.1214.1301", "build 12-03-25-21-30-00", "passport: config2", "passport: 000000000", "IBAN GB81 WEST 1234 5698 7654 32"} {
		assert.Equal(test, plain, redact(plain, defaults))
	}
}

func TestNewRouterRedactAssignmentContext(test *testing.T) {
	redact := func(sample string) string {
		encoded, err := json.Marshal(sample)
		require.NoError(test, err)
		result := dryRunBuiltIn(test, "newrouter-redact", map[string]any{"model": "off"}, `{"messages":[{"content":`+string(encoded)+`}]}`)
		require.Nil(test, result.Rejected)
		return gjson.GetBytes(result.Body, "messages.0.content").Str
	}
	for _, sample := range []string{
		"API_KEY=YOUR_API_KEY_HERE", "api_key=<your-api-key>", "token=null", "authorization=false",
		"const token = readToken();", "token=process.env.SERVICE_TOKEN", "token=$SERVICE_TOKEN",
		`token = os.environ["APP_TOKEN"]`, `token=os.environ['API_TOKEN']`, `token = process.env["APP_TOKEN"]`,
		"const token = config?.token;", "let token = settings?.auth?.accessToken;", "const token = readToken(options);",
		"const token = service.readToken(options, ctx.user);", "token: ~", "token: ~ # unset",
		"https://docs.example.org/guides/2026-12-introduction-to-react", "https://example.org/2026/12/how-to-configure-v2-plugins",
		"token=$" + "{SERVICE_TOKEN}", "token=os.getenv(\"SERVICE_TOKEN\")", "icon@2x.png logo@3x.webp",
	} {
		assert.Equal(test, sample, redact(sample))
	}
	for _, sample := range []string{
		"token=orchard", "token=\"false\"", "token=readToken(orchard)", "token=$ENV-mixed", "token=YOUR_API_KEY_HERE_987",
		"token=~", `token: "~"`, "token=~regular", "token=foo&part", "token=config?.token-mixed",
		`token="config?.token"`, `token="readToken(options)"`, `token=os.environ["API_TOKEN"]+suffix`,
		"https://example.org/get?token=null&foo=1", "https://example.org/key/9cdcaa32431ef9869a6b6632a97c290f",
	} {
		assert.Contains(test, redact(sample), "{{NR_API_KEY_")
	}
	const query = "https://example.org/get?token=FirstFake72&lang=zh&token=SecondFake24#top"
	assert.Regexp(test, `^https://example\.org/get\?token=\{\{NR_API_KEY_[a-f0-9]{16}\}\}&lang=zh&token=\{\{NR_API_KEY_[a-f0-9]{16}\}\}#top$`, redact(query))
	assert.NotContains(test, redact(`const token = readToken("SampleOnly8376");`), "SampleOnly8376")
}

func TestNewRouterRedactContactContext(test *testing.T) {
	redact := func(text string, filter bool) string {
		encoded, err := json.Marshal(text)
		require.NoError(test, err)
		config := map[string]any{"model": "off", "contextFilter": filter, "categories": []string{"phone", "email", "userhost", "api_key", "password"}}
		result := dryRunBuiltIn(test, "newrouter-redact", config, `{"messages":[{"content":`+string(encoded)+`}]}`)
		require.Nil(test, result.Rejected)
		return gjson.GetBytes(result.Body, "messages.0.content").Str
	}
	const digits = "13955" + "550419"
	for _, field := range []string{"order_id=", "userId: ", "ticket ", "taskId=", "订单号是", "编号：", "invoice #", "log trace_id="} {
		text := field + digits
		assert.Equal(test, text, redact(text, true))
		assert.NotContains(test, redact(text, false), digits)
	}
	for _, number := range []string{
		digits, "+86 139 " + "5555 0411", "+81 90-" + "5555-0147", "+33 6 12 " + "34 56 78", "+44 20 " + "7946 0181",
		"(415) 555-" + "0196", "+1 (415) " + "555-0196", "+1-415-" + "555-0141", "010-" + "55550233", "(020) " + "55550010",
	} {
		text := "Call " + number + " ext. 8329"
		assert.Regexp(test, `^Call \{\{NR_PHONE_[a-f0-9]{16}\}\} ext\. 8329$`, redact(text, true))
	}
	for _, sample := range []string{
		"git clone https://git" + "@repo.sandbox.test/project/service.git", "https://build-bot" + "@git.internal.test/a.git",
		"git clone git" + "@code.sandbox.test:group/app.git", "ssh -T git" + "@git.sandbox.test",
		"read intro@1.5x.mov and splash@2x.pdf", "icon@1.5x.png", "a@pytest.mark.parametrize", "docs@README.md", "attr@dataclasses.dataclass",
		"billing USD " + digits, "trace-" + digits, "/users/" + digits + "/history", "order #" + digits,
		"size " + digits + " bytes", "共 " + digits + " 条", "pi=3." + digits, "cost: " + digits + " ns/op", "#" + digits,
		"SERVICE_TOKEN= HOST=localhost:8100", "auth_token= --port=443", "config token: bind=127.0.0.1:4400",
		"secretKey:=base64Encode(raw)", "fn(token=token_v3)", "password = hashPassword512;",
		"npm install renderer@v32", "cache 9fba974eaaddc501@v38", "// e.g. user" + "@example.com",
		"token: # intentionally blank\nnext: valid", "token:\n  scope: read", "auth_token = get_auth_token_v2",
		"token: env.AUTH_TOKEN", "let token = request.headers.authorization;",
		"config.access_token = readToken(options);", "token = getToken(req.headers);", "duration_ms=" + digits,
		"let token: string = getToken(options);", "const apiKey: string = process.env.SERVICE_KEY;",
		"python -m pip install client-token==3.6.1", "const apiKey: string = getKey();", "let token: string | undefined;",
		"type Storage = { token: string; secret?: string }",
	} {
		assert.Equal(test, sample, redact(sample, true))
	}
	assert.Regexp(test, `^postgres://service:\{\{NR_PASSWORD_[a-f0-9]{16}\}\}@db\.sandbox\.test:5432/name$`,
		redact("postgres://service:"+"SyntheticPass17"+"@db.sandbox.test:5432/name", true))
	assert.Contains(test, redact("mail contact"+"@repo.sandbox.test", true), "{{NR_EMAIL_")
	assert.Contains(test, redact("token=env.AUTH_TOKEN-93", true), "{{NR_API_KEY_")
	assert.Contains(test, redact("token:\n  syntheticValue5", true), "{{NR_API_KEY_")
	for _, sample := range []string{"phone: " + digits + " ms", "user " + digits + " logged in", "wa.me/86" + digits, "receipt_" + digits + ".pdf"} {
		assert.NotContains(test, redact(sample, true), digits)
	}
	for _, sample := range []string{"report@lab.sandbox.test.jpg", "receipt@dept.sandbox.test.pdf", "editor" + "@inbox.md", "mail git" + "@host.sandbox.test"} {
		assert.Contains(test, redact(sample, true), "{{NR_EMAIL_")
	}
	assert.Regexp(test, `^TOKEN= API_KEY=\{\{NR_API_KEY_[a-f0-9]{16}\}\} PORT=443$`, redact("TOKEN= API_KEY=SyntheticKeyValue4 PORT=443", true))
	assert.Contains(test, redact("token= U3ludGhldGljYQ==", true), "{{NR_API_KEY_")
	assert.Contains(test, redact(`token="token_v3"`, true), "{{NR_API_KEY_")
	assert.Contains(test, redact(`token: "string"`, true), "{{NR_API_KEY_")
	for _, start := range []string{"let token: string = ", "const apiKey: string = ", "var accessToken: string = "} {
		text := start + `"offlineFixture94";`
		assert.Regexp(test, "^"+regexp.QuoteMeta(start)+`"\{\{NR_API_KEY_[a-f0-9]{16}\}\}";$`, redact(text, true))
	}
	for _, value := range []string{"readToken(orchard)", "fetchValue(unquoted)", "hashPassword256", "signIn(args);extra"} {
		assert.Contains(test, redact("token="+value, true), "{{NR_API_KEY_")
	}
	assert.Contains(test, redact(`token=abc=DEF53`, true), "{{NR_API_KEY_")
	for _, ext := range []string{".md", ".jpg", ".zip", ".heic", ".json", ".pdf", ".png", ".txt"} {
		text := "see ./files/scan" + "@docs.sandbox.test" + ext
		assert.Regexp(test, `^see \./files/\{\{NR_EMAIL_[a-f0-9]{16}\}\}`+regexp.QuoteMeta(ext)+`$`, redact(text, true))
	}
}

func TestNewRouterRedactBatchContext(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("newrouter-redact")
	require.True(t, ok)
	const name = "方" + "明"
	const otherName = "钱" + "一鸣"
	const text = "🪪 联系人：" + name + "，" + otherName + "先生，白名单，trace_id=task-A1 Codex Ada"
	const digest = "0123456789abcdef0123456789abcdef01234567"
	const other = "commit " + digest + ", api_key=" + digest
	body := `{"messages":[{"content":"` + text + `"},{"content":"` + text + `"},{"content":"` + other + `"}]}`
	span := func(text, value, label string, score float64) jsplugin.GuardSpan {
		start := jsplugin.UTF16Len(text[:strings.Index(text, value)])
		return jsplugin.GuardSpan{Start: start, End: start + jsplugin.UTF16Len(value), Label: label, Score: score}
	}
	filtered := map[string]int{}
	read := 0
	var masked []string
	transform := jsplugin.TransformContext{
		Stage: "ingress", Config: json.RawMessage(`{"words":["Codex"]}`),
		Placeholder: func(kind, value string) (string, error) {
			masked = append(masked, value)
			return "{{NR_" + kind + "_" + strings.Repeat("b", 16) + "}}", nil
		},
		Filtered: func(label string) { filtered[label]++ },
		GuardBatch: func(texts []string) ([][]jsplugin.GuardSpan, error) {
			read++
			assert.Equal(t, []string{text, other}, texts)
			return [][]jsplugin.GuardSpan{{
				span(text, otherName+"先生", "private_person", 0.96),
				span(text, "白名单", "private_person", 0.97),
				span(text, "task-A1", "account", 0.87),
				span(text, "Codex", "private_person", 0.99),
				span(text, "Ada", "private_person", 0.61),
			}, {span(other, digest, "common_secret", 0.93)}}, nil
		},
	}
	request := jsplugin.TransformRequest{Body: json.RawMessage(body)}
	result, err := plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	assert.Equal(t, 1, read)
	assert.Equal(t, []string{name, otherName, "Codex", name, otherName, "Codex", digest}, masked)
	assert.Equal(t, map[string]int{"private_person": 4, "account": 2, "common_secret": 1}, filtered)
	patched, _ := applyEffects(t, body, result)
	assert.Contains(t, patched, "}}先生，白名单，trace_id=task-A1 {{NR_TERM_")
	assert.Contains(t, patched, "commit "+digest+", api_key={{NR_API_KEY_")
	assert.Contains(t, patched, " Ada")
	transform.Config = json.RawMessage(`{"modelThreshold":0.61,"contextFilter":false}`)
	clear(filtered)
	result, err = plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	patched, _ = applyEffects(t, body, result)
	assert.NotContains(t, patched, "Ada")
	assert.NotContains(t, patched, "Codex")
	assert.Empty(t, filtered)
}

func TestNewRouterRedactKnownAndShapedValues(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("newrouter-redact")
	require.True(t, ok)
	const original = "EarlierValue"
	const shaped = "ReplacedValue"
	const body = `{"messages":[{"content":"` + original + ` api_key=` + shaped + `"}]}`
	transform := jsplugin.TransformContext{
		Stage: "ingress", Config: json.RawMessage(`{"model":"off","sessionMemory":true,"preserveKeyFormat":true}`),
		KnownSpans: func(text string) []jsplugin.GuardSpan {
			assert.Equal(t, original+" api_key=", text)
			return []jsplugin.GuardSpan{{Label: "api_key", End: len(original)}}
		},
		ProtectedSpans: func(text string) []jsplugin.GuardSpan {
			return []jsplugin.GuardSpan{{Start: strings.LastIndex(text, shaped), End: len(text)}}
		},
		Placeholder: func(kind, value string) (string, error) {
			assert.Equal(t, "API_KEY", kind)
			assert.Equal(t, original, value)
			return shaped, nil
		},
	}
	result, err := plugin.CallTransform(t.Context(), transform, jsplugin.TransformRequest{Body: json.RawMessage(body)})
	require.NoError(t, err)
	patched, _ := applyEffects(t, body, result)
	assert.Contains(t, patched, shaped+" api_key="+shaped)
	transform.Stage = "egress"
	result, err = plugin.CallTransform(t.Context(), transform, jsplugin.TransformRequest{Body: json.RawMessage(patched)})
	require.NoError(t, err)
	assert.Equal(t, "continue", result.Action)
}

type redactionImages struct {
	jsplugin.MediaSource
	ref string
}

func (images redactionImages) Attachments() []jsplugin.Attachment {
	return []jsplugin.Attachment{{Kind: "image", Ref: images.ref}}
}

func TestNewRouterRedactImageLines(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("newrouter-redact")
	require.True(t, ok)
	request := jsplugin.TransformRequest{Body: json.RawMessage(userContent(`{"type":"image_url","image_url":{"url":"[media:0]"}}`))}
	var covered []int
	transform := jsplugin.TransformContext{
		Stage: "ingress", Config: json.RawMessage(`{"imageOCR":true,"strictAttachments":true,"words":["CobaltHill"]}`),
		Media: redactionImages{ref: "[media:0]"},
		OCRLines: func(media int) ([]string, error) {
			assert.Zero(t, media)
			return []string{"header", "CobaltHill", "Ada", "footer"}, nil
		},
		GuardBatch: func(texts []string) ([][]jsplugin.GuardSpan, error) {
			assert.Equal(t, []string{"Please read.", "header", "CobaltHill", "Ada", "footer"}, texts)
			return [][]jsplugin.GuardSpan{nil, nil, nil, {{Label: "private_person", End: 3, Score: 0.97}}, nil}, nil
		},
		CoverLines: func(media int, lines []int) error {
			assert.Zero(t, media)
			covered = lines
			return nil
		},
	}
	result, err := plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	assert.Equal(t, "continue", result.Action)
	assert.Equal(t, []int{1, 2}, covered)
	assert.JSONEq(t, `[]`, string(result.Effects))
	assert.Len(t, result.Findings, 2)
	covered = nil
	transform.Config = json.RawMessage(`{"imageOCR":true,"model":"off","words":["CobaltHill"],"actions":[{"category":"term","action":"block"}]}`)
	result, err = plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	assert.Equal(t, "sensitive_content", result.Code)
	assert.Empty(t, covered)
	transform.OCRLines = nil
	result, err = plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	assert.Equal(t, "unreadable_attachment", result.Code)
	transform.Media = redactionImages{}
	result, err = plugin.CallTransform(t.Context(), transform, request)
	require.NoError(t, err)
	assert.Equal(t, "unreadable_attachment", result.Code)
}
