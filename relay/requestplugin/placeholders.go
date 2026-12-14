package requestplugin

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"new-router/common"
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
	placeholderToken  = regexp.MustCompile(`\{\{NR_[A-Z][A-Z0-9_]{0,23}_[0-9a-f]{16}\}\}`)
	errRestoreLimit   = errors.New("request has too many private values to restore safely")
	errMarkerConflict = errors.New("placeholder collision")
)

type placeholderEntry struct {
	value   string
	late    bool
	attempt int
}

func (plan *Plan) placeholder(kind, value string, call Call, instance string, pending map[string]string) (string, error) {
	if !placeholderKind.MatchString(kind) || value == "" || len(value) > maxPlaceholderValue {
		return "", errors.New("invalid placeholder category or size")
	}
	tokenID := 0
	if call.Token != nil {
		tokenID = call.Token.ID
	}
	var input strings.Builder
	for _, part := range []string{"newrouter-redact:v1", strconv.Itoa(call.User.ID), strconv.Itoa(tokenID), instance, kind, value} {
		input.WriteString(strconv.Itoa(len(part)))
		input.WriteByte(':')
		input.WriteString(part)
	}
	marker := "{{NR_" + kind + "_" + common.GenerateHMAC(input.String())[:16] + "}}"
	if existing, known := pending[marker]; known {
		if existing != value {
			return "", errMarkerConflict
		}
	} else if len(pending) >= maxPlaceholderCount {
		return "", errRestoreLimit
	}
	pending[marker] = value
	return marker, nil
}

func (plan *Plan) commitPlaceholders(pending map[string]string, call Call) error {
	plan.restoreMu.Lock()
	defer plan.restoreMu.Unlock()
	count, size := len(plan.restoreValues), plan.restoreBytes
	for marker, value := range pending {
		if entry, known := plan.restoreValues[marker]; known {
			if entry.value != value {
				return errMarkerConflict
			}
			continue
		}
		count++
		size += len(value)
	}
	if count > maxPlaceholderCount || size > maxPlaceholderBytes {
		return errRestoreLimit
	}
	if plan.restoreValues == nil {
		plan.restoreValues = make(map[string]placeholderEntry, count)
	}
	for marker, value := range pending {
		if existing, known := plan.restoreValues[marker]; !known || existing.late {
			plan.restoreValues[marker] = placeholderEntry{value: value, late: call.Late, attempt: call.Attempt}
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

func (restore *replyRestorer) text(text string, escaped bool) string {
	if !strings.Contains(text, "{{NR_") {
		return text
	}
	restore.plan.restoreMu.RLock()
	defer restore.plan.restoreMu.RUnlock()
	return placeholderToken.ReplaceAllStringFunc(text, func(marker string) string {
		entry, ok := restore.plan.restoreValues[marker]
		if !ok || entry.late && entry.attempt != restore.attempt || restore.expanded >= maxRestoredBytes {
			return marker
		}
		value := entry.value
		if escaped {
			encoded, _ := json.Marshal(value)
			value = string(encoded[1 : len(encoded)-1])
		}
		restore.expanded += max(0, len(value)-len(marker))
		if restore.expanded > maxRestoredBytes {
			return marker
		}
		return value
	})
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
