package requestplugin

import (
	"fmt"
	"strconv"
	"strings"

	"new-router/relaykit/types"

	"github.com/tidwall/gjson"
)

type restoreField struct {
	path    string
	text    string
	lane    string
	escaped bool
}

type restoreScan struct {
	fields []restoreField
	stream bool
}

func restoreFields(format types.RelayFormat, body []byte, stream bool) []restoreField {
	root := gjson.ParseBytes(body)
	if !root.IsObject() {
		return nil
	}
	scan := restoreScan{stream: stream}
	switch format {
	case types.RelayFormatOpenAI:
		scan.chat(root)
	case types.RelayFormatOpenAIResponses, types.RelayFormatOpenAIRealtime:
		scan.responses(root)
	case types.RelayFormatClaude:
		scan.claude(root)
	case types.RelayFormatGemini:
		scan.gemini(root)
	}
	return scan.fields
}

func restoreArray(value gjson.Result) []gjson.Result {
	if !value.IsArray() {
		return nil
	}
	return value.Array()
}

func restoreLane(prefix, member string) string {
	if prefix == "" {
		return ""
	}
	return prefix + member
}

func (scan *restoreScan) add(value gjson.Result, path, lane string, escaped bool) {
	if value.Type != gjson.String || value.Str == "" {
		return
	}
	if !scan.stream {
		lane = ""
	}
	scan.fields = append(scan.fields, restoreField{path: path, text: value.Str, lane: lane, escaped: escaped})
}

func (scan *restoreScan) arguments(value gjson.Result, path, lane string, escaped bool, depth int) {
	if value.Type == gjson.String {
		scan.add(value, path, lane, escaped)
		return
	}
	if depth >= 64 || value.Type != gjson.JSON {
		return
	}
	value.ForEach(func(key, child gjson.Result) bool {
		segment := gjson.Escape(key.String())
		if strings.HasPrefix(segment, ":") {
			segment = `\` + segment
		}
		scan.arguments(child, path+"."+segment, "", false, depth+1)
		return true
	})
}

func (scan *restoreScan) chat(root gjson.Result) {
	for position, choice := range restoreArray(root.Get("choices")) {
		prefix := fmt.Sprintf("choices.%d.", position)
		lane := strconv.Itoa(choiceIndex(choice, position)) + "/"
		scan.add(choice.Get("text"), prefix+"text", lane+"text", false)
		message := choice.Get("delta")
		if message.IsObject() {
			prefix += "delta."
		} else {
			message, prefix, lane = choice.Get("message"), prefix+"message.", ""
		}
		for _, key := range []string{"content", "reasoning", "reasoning_content", "refusal"} {
			scan.add(message.Get(key), prefix+key, restoreLane(lane, key), false)
		}
		scan.arguments(message.Get("function_call.arguments"), prefix+"function_call.arguments", restoreLane(lane, "function_call.arguments"), true, 0)
		for index, part := range restoreArray(message.Get("content")) {
			partLane := restoreLane(lane, "content/"+strconv.Itoa(choiceIndex(part, index)))
			scan.add(part.Get("text"), fmt.Sprintf("%scontent.%d.text", prefix, index), partLane, false)
		}
		for index, tool := range restoreArray(message.Get("tool_calls")) {
			for _, key := range []string{"function.arguments", "custom.input"} {
				toolLane := restoreLane(lane, key+"/"+strconv.Itoa(choiceIndex(tool, index)))
				scan.arguments(tool.Get(key), fmt.Sprintf("%stool_calls.%d.%s", prefix, index, key), toolLane, key == "function.arguments", 0)
			}
		}
	}
}

func (scan *restoreScan) responses(root gjson.Result) {
	if !scan.stream {
		scan.responseOutput(root, "")
		return
	}
	switch event := root.Get("type").Str; event {
	case "response.content_part.added", "response.content_part.done", "response.reasoning_summary_part.added", "response.reasoning_summary_part.done":
		scan.responsePart(root.Get("part"), "part")
	case "response.output_item.added", "response.output_item.done", "conversation.item.created", "conversation.item.added", "conversation.item.done":
		scan.responseItem(root.Get("item"), "item")
	case "response.completed", "response.incomplete", "response.failed", "response.done", "response.cancelled", "response.canceled":
		scan.responseOutput(root.Get("response"), "response.")
	default:
		name, ok := strings.CutPrefix(event, "response.")
		if !ok {
			return
		}
		kind, suffix, _ := strings.Cut(name, ".")
		var key string
		switch kind {
		case "text", "output_text", "reasoning_text", "reasoning_summary_text":
			key = "text"
		case "function_call_arguments", "mcp_call_arguments":
			key = "arguments"
		case "custom_tool_call_input":
			key = "input"
		case "code_interpreter_call_code":
			key = "code"
		case "audio_transcript", "output_audio_transcript":
			key = "transcript"
		case "refusal":
			key = "refusal"
		default:
			return
		}
		switch suffix {
		case "delta":
			lane := fmt.Sprintf("%s/%s/%s/%d/%d/%d", event, root.Get("response_id").Raw, root.Get("item_id").Raw,
				root.Get("output_index").Int(), root.Get("content_index").Int(), root.Get("summary_index").Int())
			scan.add(root.Get("delta"), "delta", lane, key == "arguments")
		case "done":
			if key == "arguments" {
				scan.arguments(root.Get(key), key, "", true, 0)
			} else {
				scan.add(root.Get(key), key, "", false)
			}
		}
	}
}

func (scan *restoreScan) responseOutput(response gjson.Result, prefix string) {
	scan.add(response.Get("output_text"), prefix+"output_text", "", false)
	for index, item := range restoreArray(response.Get("output")) {
		scan.responseItem(item, fmt.Sprintf("%soutput.%d", prefix, index))
	}
}

func (scan *restoreScan) responseItem(item gjson.Result, path string) {
	switch item.Get("type").Str {
	case "message", "reasoning":
		if item.Get("encrypted_content").Str != "" || item.Get("signature").Str != "" {
			return
		}
		for _, key := range []string{"content", "summary"} {
			for index, part := range restoreArray(item.Get(key)) {
				scan.responsePart(part, fmt.Sprintf("%s.%s.%d", path, key, index))
			}
		}
	case "function_call", "mcp_call", "mcp_approval_request", "tool_search_call":
		scan.arguments(item.Get("arguments"), path+".arguments", "", true, 0)
		if item.Get("type").Str == "mcp_call" {
			scan.arguments(item.Get("output"), path+".output", "", false, 0)
		}
	case "custom_tool_call":
		scan.arguments(item.Get("input"), path+".input", "", false, 0)
	case "shell_call", "local_shell_call", "computer_call":
		scan.arguments(item.Get("action"), path+".action", "", false, 0)
	case "apply_patch_call":
		scan.arguments(item.Get("operation"), path+".operation", "", false, 0)
	case "code_interpreter_call":
		scan.add(item.Get("code"), path+".code", "", false)
	}
}

func (scan *restoreScan) responsePart(part gjson.Result, path string) {
	switch part.Get("type").Str {
	case "output_text", "text", "summary_text", "reasoning_text":
		scan.add(part.Get("text"), path+".text", "", false)
	case "refusal":
		scan.add(part.Get("refusal"), path+".refusal", "", false)
	case "audio", "output_audio":
		scan.add(part.Get("transcript"), path+".transcript", "", false)
	}
}

func (scan *restoreScan) claude(root gjson.Result) {
	lane := root.Get("index").String() + "/"
	switch root.Get("type").Str {
	case "content_block_start":
		scan.claudeBlock(root.Get("content_block"), "content_block", lane)
	case "content_block_delta":
		delta := root.Get("delta")
		switch delta.Get("type").Str {
		case "text_delta":
			scan.add(delta.Get("text"), "delta.text", lane+"text", false)
		case "input_json_delta":
			scan.add(delta.Get("partial_json"), "delta.partial_json", lane+"input", true)
		}
	default:
		for index, block := range restoreArray(root.Get("content")) {
			scan.claudeBlock(block, "content."+strconv.Itoa(index), "")
		}
	}
}

func (scan *restoreScan) claudeBlock(block gjson.Result, path, lane string) {
	switch kind := block.Get("type").Str; kind {
	case "text", "thinking":
		if block.Get("signature").Str == "" && (kind != "thinking" || !scan.stream) {
			scan.add(block.Get(kind), path+"."+kind, restoreLane(lane, kind), false)
		}
	case "tool_use", "server_tool_use", "mcp_tool_use":
		scan.arguments(block.Get("input"), path+".input", "", true, 0)
	case "tool_result":
		content := block.Get("content")
		if content.Type == gjson.String {
			scan.add(content, path+".content", "", false)
			return
		}
		for index, part := range restoreArray(content) {
			scan.add(part.Get("text"), fmt.Sprintf("%s.content.%d.text", path, index), "", false)
		}
	}
}

func (scan *restoreScan) gemini(root gjson.Result) {
	for position, candidate := range restoreArray(root.Get("candidates")) {
		for index, part := range restoreArray(candidate.Get("content.parts")) {
			path := fmt.Sprintf("candidates.%d.content.parts.%d.", position, index)
			lane := fmt.Sprintf("%d/%d/", choiceIndex(candidate, position), index)
			if part.Get("thoughtSignature").Str == "" && part.Get("thought_signature").Str == "" {
				scan.add(part.Get("text"), path+"text", lane+strconv.FormatBool(part.Get("thought").Bool()), false)
			}
			scan.add(part.Get("executableCode.code"), path+"executableCode.code", "", false)
			scan.add(part.Get("codeExecutionResult.output"), path+"codeExecutionResult.output", "", false)
			for _, key := range []string{"functionCall", "function_call"} {
				call := part.Get(key)
				if !call.IsObject() {
					continue
				}
				scan.arguments(call.Get("args"), path+key+".args", "", true, 0)
				for _, keys := range [][3]string{{"partialArgs", "stringValue", "jsonPath"}, {"partial_args", "string_value", "json_path"}} {
					for argIndex, arg := range restoreArray(call.Get(keys[0])) {
						argPath := fmt.Sprintf("%s%s.%s.%d.%s", path, key, keys[0], argIndex, keys[1])
						scan.add(arg.Get(keys[1]), argPath, lane+"args/"+arg.Get(keys[2]).Str, false)
					}
				}
			}
			for _, key := range []string{"functionResponse", "function_response"} {
				response := part.Get(key)
				if response.IsObject() {
					scan.arguments(response.Get("response"), path+key+".response", "", false, 0)
				}
			}
		}
	}
}
