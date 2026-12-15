package requestplugin

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"new-router/pkg/astrlinkguard"
	"new-router/pkg/jsplugin"
	"new-router/relaykit/types"

	"github.com/tidwall/sjson"
)

const (
	maxPlaceholderCount = 4096
	maxPlaceholderBytes = 1 << 20
	maxPlaceholderValue = 64 << 10
	maxRestoredBytes    = 8 << 20
)

var (
	placeholderKind   = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,23}$`)
	errRestoreLimit   = errors.New("request has too many private values to restore safely")
	errMarkerConflict = errors.New("placeholder collision")
)

type placeholderEntry struct {
	value   string
	kind    string
	scope   string
	history bool
	shaped  bool
	late    bool
	attempt int
}

func stagePlaceholder(kind, value, prefix, scope string, pending map[string]placeholderEntry, preserve bool) (string, error) {
	if !placeholderKind.MatchString(kind) || value == "" || len(value) > maxPlaceholderValue {
		return "", errors.New("invalid placeholder category or size")
	}
	digest := digestParts(prefix, kind, value)
	marker := "{{NR_" + kind + "_" + digest[:16] + "}}"
	shaped := false
	if preserve && (kind == "API_KEY" || kind == "COMMON_SECRET") {
		if substitute := shapeKey(value, digest); substitute != "" {
			marker, shaped = substitute, true
		}
	}
	return registerPlaceholder(pending, marker, placeholderEntry{kind: kind, value: value, scope: scope, shaped: shaped})
}

func registerPlaceholder(pending map[string]placeholderEntry, marker string, entry placeholderEntry) (string, error) {
	if existing, known := pending[marker]; known {
		if existing.value != entry.value || existing.scope != entry.scope || existing.kind != entry.kind {
			return "", errMarkerConflict
		}
	} else if len(pending) >= maxPlaceholderCount {
		return "", errRestoreLimit
	}
	entry.value = strings.Clone(entry.value)
	pending[marker] = entry
	return marker, nil
}

func (plan *Plan) commitPlaceholders(pending map[string]placeholderEntry, call Call) error {
	plan.restoreMu.Lock()
	defer plan.restoreMu.Unlock()
	count, size := len(plan.restoreValues), plan.restoreBytes
	for marker, incoming := range pending {
		if entry, known := plan.restoreValues[marker]; known {
			if entry.value != incoming.value || entry.scope != incoming.scope {
				return errMarkerConflict
			}
			continue
		}
		count++
		size += len(incoming.value)
	}
	if count > maxPlaceholderCount || size > maxPlaceholderBytes {
		return errRestoreLimit
	}
	if plan.restoreValues == nil {
		plan.restoreValues = make(map[string]placeholderEntry, count)
	}
	for marker, incoming := range pending {
		if existing, known := plan.restoreValues[marker]; !known || existing.late {
			incoming.late, incoming.attempt = call.Late, call.Attempt
			plan.restoreValues[marker] = incoming
			if incoming.shaped && !known {
				plan.restoreShapes.add(marker)
			}
		}
	}
	plan.restoreBytes = size
	return nil
}

func (plan *Plan) clearLatePlaceholders(attempt int) {
	plan.restoreMu.Lock()
	defer plan.restoreMu.Unlock()
	for marker, entry := range plan.restoreValues {
		if entry.late && entry.attempt != attempt {
			delete(plan.restoreValues, marker)
			if entry.shaped {
				plan.restoreShapes.remove(marker)
			}
			plan.restoreBytes -= len(entry.value)
		}
	}
}

func (plan *Plan) hasPlaceholders(attempt int) bool {
	if plan == nil || plan.redactor == nil {
		return false
	}
	plan.restoreMu.RLock()
	defer plan.restoreMu.RUnlock()
	for _, entry := range plan.restoreValues {
		if !entry.late || entry.attempt == attempt {
			return true
		}
	}
	return false
}

type replyRestorer struct {
	plan     *Plan
	attempt  int
	expanded int
}

func (restore *replyRestorer) replace(text string, escaped, stream bool) (string, string) {
	plan := restore.plan
	plan.restoreMu.RLock()
	defer plan.restoreMu.RUnlock()
	var output strings.Builder
	start := 0
	for index := 0; index < len(text); {
		var marker string
		var width int
		var partial bool
		const markerStarts = "{\\%&Nn"
		letter := text[index]
		if strings.IndexByte(markerStarts, letter) >= 0 && (index == 0 || text[index-1] != '{' && (letter != 'N' && letter != 'n' || !markerByte(text[index-1]))) {
			marker, width, partial = readMarker(text[index:], stream)
		}
		if len(plan.restoreShapes) != 0 && marker == "" {
			waiting := partial
			marker, partial = plan.restoreShapes.match(text[index:], stream)
			partial = partial || waiting && marker == ""
			width = len(marker)
		} else if marker == "" && !partial {
			next := strings.IndexAny(text[index+1:], markerStarts)
			if next < 0 {
				break
			}
			index += next + 1
			continue
		}
		if stream && partial {
			output.WriteString(text[start:index])
			return output.String(), text[index:]
		}
		if marker == "" {
			index++
			continue
		}
		entry, found := plan.restoreValues[marker]
		if found && (!entry.late || entry.attempt == restore.attempt) && restore.expanded < maxRestoredBytes {
			value := entry.value
			if escaped {
				encoded, _ := json.Marshal(value)
				value = string(encoded[1 : len(encoded)-1])
			}
			restore.expanded += max(0, len(value)-width)
			if restore.expanded <= maxRestoredBytes {
				output.WriteString(text[start:index])
				output.WriteString(value)
				start = index + width
				redactionStats.restored(entry.history)
			}
		}
		index += width
	}
	if start == 0 {
		return text, ""
	}
	output.WriteString(text[start:])
	return output.String(), ""
}

func (restore *replyRestorer) text(text string, escaped bool) string {
	result, _ := restore.replace(text, escaped, false)
	return result
}

func (restore *replyRestorer) whole(format types.RelayFormat, body []byte) []byte {
	for _, field := range restoreFields(format, body, false) {
		if text := restore.text(field.text, field.escaped); text != field.text {
			if next, err := sjson.SetBytes(body, field.path, text); err == nil {
				body = next
			}
		}
	}
	return body
}

func guardUTF16(text string, spans []astrlinkguard.Span) []jsplugin.GuardSpan {
	result := make([]jsplugin.GuardSpan, len(spans))
	previous, offset := 0, 0
	for index, span := range spans {
		if previous > span.Start {
			previous, offset = 0, 0
		}
		start := offset + jsplugin.UTF16Len(text[previous:span.Start])
		offset = start + jsplugin.UTF16Len(text[span.Start:span.End])
		previous = span.End
		result[index] = jsplugin.GuardSpan{Start: start, End: offset, Label: span.Label, Score: span.Score}
	}
	return result
}
