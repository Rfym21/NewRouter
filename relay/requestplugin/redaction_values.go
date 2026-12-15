package requestplugin

import (
	"encoding/hex"
	"regexp"
	"slices"
	"strings"

	"new-router/pkg/jsplugin"
)

const shapePrefixSize = 8

var keyHead = regexp.MustCompile(`^(?:sk-(?:ant-(?:api03|oat01|admin01)-|proj-|svcacct-|or-v1-)|github_pat_|[a-zA-Z]{1,5}[-_]|AKIA|ASIA|AIza)`)

func shapeKey(value, digest string) string {
	if len(value) < shapePrefixSize || len(value) > 120 {
		return ""
	}
	head := keyHead.FindString(value)
	if head == "" && !strings.ContainsAny(value, "0123456789") {
		return ""
	}
	output := []byte(value)
	stream, _ := hex.DecodeString(digest)
	hexOnly := strings.Trim(value[len(head):], "0123456789abcdefABCDEF.-_") == ""
	changed := 0
	for index := len(head); index < len(output); index++ {
		letter := value[index]
		var base, count byte
		switch {
		case letter >= 'a' && letter <= 'z':
			base, count = 'a', 26
		case letter >= 'A' && letter <= 'Z':
			base, count = 'A', 26
		case letter >= '0' && letter <= '9':
			base, count = '0', 10
		case letter == '-' || letter == '_' || letter == '.':
			continue
		default:
			return ""
		}
		if hexOnly && count == 26 {
			count = 6
		}
		if changed == len(stream) {
			digest = digestParts("newrouter-redact:shape", digest)
			next, _ := hex.DecodeString(digest)
			stream = append(stream, next...)
		}
		output[index] = base + stream[changed]%count
		changed++
	}
	if changed < 6 || string(output) == value {
		return ""
	}
	return string(output)
}

type shapeIndex map[string][]string

func (index *shapeIndex) add(marker string) {
	if *index == nil {
		*index = make(shapeIndex)
	}
	key := marker[:shapePrefixSize]
	(*index)[key] = append((*index)[key], marker)
}

func (index shapeIndex) remove(marker string) {
	key := marker[:shapePrefixSize]
	index[key] = slices.DeleteFunc(index[key], func(value string) bool { return value == marker })
	if len(index[key]) == 0 {
		delete(index, key)
	}
}

func (index shapeIndex) match(text string, stream bool) (string, bool) {
	if len(text) < shapePrefixSize {
		if stream {
			for key := range index {
				if strings.HasPrefix(key, text) {
					return "", true
				}
			}
		}
		return "", false
	}
	longest := ""
	for _, marker := range index[text[:shapePrefixSize]] {
		if strings.HasPrefix(text, marker) && len(marker) > len(longest) {
			longest = marker
		}
		if stream && len(marker) > len(text) && strings.HasPrefix(marker, text) {
			return "", true
		}
	}
	return longest, false
}

var markerWrappers = [][2]string{
	{"{{", "}}"}, {"{", "}"}, {`\{\{`, `\}\}`}, {`\\{\\{`, `\\}\\}`},
	{"%7B%7B", "%7D%7D"}, {"&#123;&#123;", "&#125;&#125;"}, {"&#x7b;&#x7b;", "&#x7d;&#x7d;"},
}

func markerByte(letter byte) bool {
	return letter >= 'A' && letter <= 'Z' || letter >= 'a' && letter <= 'z' || letter >= '0' && letter <= '9' || letter == '_'
}

func readMarker(text string, stream bool) (string, int, bool) {
	index := 0
	closing := ""
	if text[0] != 'N' && text[0] != 'n' {
		for _, pair := range markerWrappers {
			opening := pair[0]
			if !strings.EqualFold(text[:min(len(text), len(opening))], opening[:min(len(text), len(opening))]) {
				continue
			}
			if len(text) < len(opening) {
				return "", 0, stream
			}
			index, closing = len(opening), pair[1]
			break
		}
		if closing == "" {
			return "", 0, false
		}
	}
	var core [44]byte
	count, escapes := 0, 0
	for ; index < len(text) && index < 96; index++ {
		letter := text[index]
		if closing != "" && (letter == ' ' || letter == '\t' || letter == '\r' || letter == '\n') {
			continue
		}
		if letter == '\\' && escapes < 2 && (count < 21 || core[count-17] != '_') {
			escapes++
			continue
		}
		if !markerByte(letter) || escapes != 0 && letter != '_' {
			break
		}
		escapes = 0
		if letter >= 'a' && letter <= 'z' {
			letter -= 'a' - 'A'
		}
		if count >= len(core) || count < 3 && letter != "NR_"[count] {
			return "", 0, false
		}
		core[count] = letter
		count++
	}
	if index == len(text) && stream && index < 96 {
		return "", 0, true
	}
	if count < 21 || core[count-17] != '_' || escapes != 0 || index >= 96 {
		return "", 0, false
	}
	if closing == "" && index < len(text) && text[index] == '}' {
		return "", 0, false
	}
	suffix := text[index:]
	if len(suffix) < len(closing) {
		return "", 0, stream && strings.EqualFold(suffix, closing[:len(suffix)])
	}
	if !strings.EqualFold(suffix[:len(closing)], closing) {
		return "", 0, false
	}
	marker := "{{" + string(core[:count-16]) + strings.ToLower(string(core[count-16:count])) + "}}"
	return marker, index + len(closing), false
}

func (plan *Plan) hasShapes() bool {
	plan.restoreMu.RLock()
	defer plan.restoreMu.RUnlock()
	return len(plan.restoreShapes) > 0
}

func (plan *Plan) protectedValues(text string, pending map[string]placeholderEntry, attempt int) []jsplugin.GuardSpan {
	var matches []jsplugin.GuardSpan
	plan.restoreMu.RLock()
	defer plan.restoreMu.RUnlock()
	for _, bucket := range plan.restoreShapes {
		for _, marker := range bucket {
			entry := plan.restoreValues[marker]
			if !entry.late || entry.attempt == attempt {
				matches = valueMatches(matches, text, marker, entry.kind)
			}
		}
	}
	for marker, entry := range pending {
		if entry.shaped {
			matches = valueMatches(matches, text, marker, entry.kind)
		}
	}
	return matches
}

func knownValues(text string, pending map[string]placeholderEntry, scope string) []jsplugin.GuardSpan {
	var matches []jsplugin.GuardSpan
	for _, entry := range pending {
		if entry.scope == scope && scope != "" {
			matches = valueMatches(matches, text, entry.value, entry.kind)
		}
	}
	return matches
}

func valueMatches(matches []jsplugin.GuardSpan, text, value, kind string) []jsplugin.GuardSpan {
	if value == "" || len(value) > len(text) {
		return matches
	}
	offset := 0
	for len(matches) <= maxPlaceholderCount {
		before, after, found := strings.Cut(text, value)
		if !found {
			break
		}
		start := offset + jsplugin.UTF16Len(before)
		offset = start + jsplugin.UTF16Len(value)
		matches = append(matches, jsplugin.GuardSpan{Start: start, End: offset, Label: strings.ToLower(kind)})
		text = after
	}
	return matches
}
