package requestplugin

import (
	"strings"
	"testing"

	"new-router/relaykit/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func TestRestoreFieldsOnlyEditsProtocolText(t *testing.T) {
	for _, sample := range []struct {
		name    string
		format  types.RelayFormat
		body    string
		stream  bool
		escaped int
	}{
		{"chat", types.RelayFormatOpenAI, `{"id":"keep","choices":[{"message":{"content":"edit","reasoning":"edit","tool_calls":[{"id":"keep","function":{"name":"keep","arguments":"edit"}},{"custom":{"input":"edit"}}],"function_call":{"arguments":"edit"}}}],"usage":{"text":"keep"}}`, false, 2},
		{"chat parts", types.RelayFormatOpenAI, `{"choices":[{"message":{"content":[{"type":"text","text":"edit"},{"type":"image","image":"keep"}],"reasoning_content":"edit"}}]}`, false, 0},
		{"responses", types.RelayFormatOpenAIResponses, `{"output":[{"type":"message","content":[{"type":"output_text","text":"edit"}]},{"type":"function_call","arguments":"edit","name":"keep"},{"type":"custom_tool_call","input":"edit"},{"type":"reasoning","summary":[{"type":"summary_text","text":"edit"}]},{"type":"reasoning","encrypted_content":"keep","summary":[{"type":"summary_text","text":"keep"}]}]}`, false, 1},
		{"responses final", types.RelayFormatOpenAIResponses, `{"type":"response.completed","response":{"output":[{"type":"mcp_call","arguments":"edit","server_label":"keep"},{"type":"message","content":[{"type":"output_text","text":"edit"}]}]}}`, true, 1},
		{"responses cancelled", types.RelayFormatOpenAIResponses, `{"type":"response.cancelled","response":{"output_text":"edit"}}`, true, 0},
		{"responses canceled", types.RelayFormatOpenAIResponses, `{"type":"response.canceled","response":{"output_text":"edit"}}`, true, 0},
		{"responses item", types.RelayFormatOpenAIResponses, `{"type":"response.output_item.done","item":{"type":"function_call","name":"keep","arguments":"edit"}}`, true, 1},
		{"realtime tool", types.RelayFormatOpenAIRealtime, `{"type":"response.output_item.done","item":{"type":"function_call","id":"keep","name":"keep","arguments":"edit"}}`, true, 1},
		{"responses argument", types.RelayFormatOpenAIResponses, `{"type":"response.function_call_arguments.done","arguments":"edit","name":"keep"}`, true, 1},
		{"responses content", types.RelayFormatOpenAIResponses, `{"type":"response.content_part.done","part":{"type":"output_text","text":"edit"}}`, true, 0},
		{"claude", types.RelayFormatClaude, `{"content":[{"type":"tool_use","name":"keep","id":"keep","input":{"name":"edit","nested":["edit",0,null]}},{"type":"tool_result","content":[{"type":"text","text":"edit"}]},{"type":"thinking","thinking":"keep","signature":"keep"},{"type":"thinking","thinking":"edit"},{"type":"text","text":"edit"}]}`, false, 0},
		{"gemini", types.RelayFormatGemini, `{"candidates":[{"content":{"parts":[{"text":"edit"},{"functionCall":{"name":"keep","args":{"value":"edit"}},"thoughtSignature":"keep"},{"functionResponse":{"name":"keep","response":{"value":"edit"}}},{"thought":true,"text":"keep","thoughtSignature":"keep"},{"inlineData":{"data":"keep"}}]}}]}`, false, 0},
		{"realtime", types.RelayFormatOpenAIRealtime, `{"type":"conversation.item.created","item":{"type":"message","content":[{"type":"audio","transcript":"edit","audio":"keep"}]}}`, true, 0},
		{"realtime final", types.RelayFormatOpenAIRealtime, `{"type":"response.done","response":{"output":[{"type":"function_call","arguments":"edit","name":"keep"}]}}`, true, 1},
		{"argument keys", types.RelayFormatClaude, `{"content":[{"type":"tool_use","input":{"a.b":[{":key":{"?*#|@":"edit","0":"edit","":"edit","\\special":"edit"}}],"a":{"b":true},"count":99999999999999999999}}]}`, false, 0},
	} {
		t.Run(sample.name, func(t *testing.T) {
			body := []byte(sample.body)
			fields := restoreFields(sample.format, body, sample.stream)
			require.Len(t, fields, strings.Count(sample.body, `"edit"`))
			escaped := 0
			for _, field := range fields {
				assert.Empty(t, field.lane)
				assert.Equal(t, "edit", field.text)
				if field.escaped {
					escaped++
				}
				updated, err := sjson.SetBytes(body, field.path, "restored")
				require.NoError(t, err)
				body = updated
			}
			assert.Equal(t, sample.escaped, escaped)
			assert.Equal(t, strings.ReplaceAll(sample.body, `"edit"`, `"restored"`), string(body))
		})
	}
}

func TestRestoreFieldsDeltaLanes(t *testing.T) {
	for _, sample := range []struct {
		format  types.RelayFormat
		body    string
		escaped bool
	}{
		{types.RelayFormatOpenAI, `{"choices":[{"index":2,"delta":{"content":"start","reasoning_content":"start","tool_calls":[{"index":1,"function":{"arguments":"start"}},{"index":2,"function":{"arguments":"start"}}]}},{"index":3,"delta":{"content":"start"}}]}`, false},
		{types.RelayFormatOpenAIResponses, `{"type":"response.function_call_arguments.delta","item_id":"tool","delta":"start"}`, true},
		{types.RelayFormatOpenAIResponses, `{"type":"response.custom_tool_call_input.delta","item_id":"tool","delta":"start"}`, false},
		{types.RelayFormatOpenAIRealtime, `{"type":"response.output_text.delta","item_id":"message","delta":"start"}`, false},
		{types.RelayFormatClaude, `{"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"start"}}`, true},
		{types.RelayFormatGemini, `{"candidates":[{"index":2,"content":{"parts":[{"text":"start"},{"functionCall":{"partialArgs":[{"jsonPath":"$.first","stringValue":"start"},{"jsonPath":"$.second","stringValue":"start"}]}}]}},{"index":3,"content":{"parts":[{"text":"start"}]}}]}`, false},
	} {
		fields := restoreFields(sample.format, []byte(sample.body), true)
		later := restoreFields(sample.format, []byte(strings.ReplaceAll(sample.body, "start", "end")), true)
		require.Len(t, fields, strings.Count(sample.body, `"start"`))
		require.Len(t, later, len(fields))
		lanes := map[string]bool{}
		for index, field := range fields {
			assert.NotEmpty(t, field.lane)
			assert.False(t, lanes[field.lane])
			lanes[field.lane] = true
			assert.Equal(t, field.lane, later[index].lane)
			assert.Equal(t, "start", gjson.Get(sample.body, field.path).Str)
			assert.Equal(t, sample.escaped || strings.HasSuffix(field.path, ".arguments"), field.escaped)
		}
	}
}

func TestRestoreFieldsLimits(t *testing.T) {
	deep := `{"content":[{"type":"tool_use","input":` + strings.Repeat("[", 100) + `"deep"` + strings.Repeat("]", 100) + `}]}`
	assert.Empty(t, restoreFields(types.RelayFormatClaude, []byte(deep), false))
	assert.Empty(t, restoreFields(types.RelayFormatOpenAI, []byte(`{"choices":{"message":{"content":"skip"}}}`), false))
	assert.Empty(t, restoreFields(types.RelayFormatOpenAIResponses, []byte(`{"type":"text.delta","delta":"skip"}`), true))
	assert.Empty(t, restoreFields(types.RelayFormatOpenAIRealtime, []byte(`{"type":"response.audio.delta","delta":"audio"}`), true))
	assert.Empty(t, restoreFields(types.RelayFormatClaude, []byte(`{"type":"content_block_delta","delta":{"type":"signature_delta","signature":"skip"}}`), true))
	assert.Empty(t, restoreFields(types.RelayFormatClaude, []byte(`{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"skip"}}`), true))
}

func TestRestoreFieldsFragmentBoundaries(t *testing.T) {
	for _, sample := range []struct {
		format types.RelayFormat
		first  string
		next   string
		other  string
	}{
		{types.RelayFormatOpenAI,
			`{"choices":[{"index":2,"delta":{"tool_calls":[{"index":4,"id":"call","function":{"arguments":"first"}}]}}]}`,
			`{"choices":[{"index":2,"delta":{"tool_calls":[{"index":4,"function":{"arguments":"next"}}]}}]}`,
			`{"choices":[{"index":2,"delta":{"tool_calls":[{"index":5,"function":{"arguments":"other"}}]}}]}`},
		{types.RelayFormatOpenAIResponses,
			`{"type":"response.output_text.delta","item_id":"msg","content_index":2,"delta":"first"}`,
			`{"type":"response.output_text.delta","item_id":"msg","content_index":2,"delta":"next"}`,
			`{"type":"response.output_text.delta","item_id":"msg","content_index":3,"delta":"other"}`},
		{types.RelayFormatClaude,
			`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":"first"}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"next"}}`,
			`{"type":"content_block_delta","index":3,"delta":{"type":"text_delta","text":"other"}}`},
		{types.RelayFormatGemini,
			`{"candidates":[{"content":{"parts":[{"functionCall":{"id":"call","partialArgs":[{"jsonPath":"$.key","stringValue":"first","willContinue":true}]}}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.key","stringValue":"next"}]}}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.other","stringValue":"other"}]}}]}}]}`},
	} {
		lane := func(body string) string {
			fields := restoreFields(sample.format, []byte(body), true)
			require.Len(t, fields, 1)
			require.NotEmpty(t, fields[0].lane)
			return fields[0].lane
		}
		first := lane(sample.first)
		assert.Equal(t, first, lane(sample.next))
		assert.NotEqual(t, first, lane(sample.other))
	}
}
