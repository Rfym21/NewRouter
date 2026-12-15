package requestplugin

import (
	"container/list"
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"new-router/common"
	"new-router/pkg/astrlinkguard"
	"new-router/pkg/jsplugin"

	"github.com/tidwall/gjson"
)

const (
	redactionTTL      = 30 * time.Minute
	maxSessionEntries = 256
	maxSessionSize    = 128 << 10
	maxHistorySize    = 32 << 20
)

var sessionIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_:.\-]{0,191}$`)

func redactionSession(request *http.Request, body []byte) string {
	for _, header := range []string{"X-NewRouter-Session-ID", "Session_id", "X-Session-ID", "Conversation-ID", "X-Conversation-ID"} {
		if values := request.Header.Values(header); len(values) > 0 {
			if len(values) == 1 && sessionIDPattern.MatchString(values[0]) {
				return header + ":" + values[0]
			}
			return ""
		}
	}
	for _, path := range []string{"conversation.id", "conversation", "conversation_id", "session_id", "metadata.session_id", "metadata.conversation_id"} {
		if value := gjson.GetBytes(body, path); value.Type == gjson.String && sessionIDPattern.MatchString(value.Str) {
			return path + ":" + value.Str
		}
	}
	return ""
}

func failedRedactionReply(data []byte) bool {
	parsed := gjson.ParseBytes(data)
	if failure := parsed.Get("error"); failure.Exists() && failure.Type != gjson.Null {
		return true
	}
	switch parsed.Get("type").Str {
	case "error", "response.failed", "response.cancelled", "response.canceled", "response.incomplete":
		return true
	}
	switch parsed.Get("status").Str {
	case "failed", "cancelled", "canceled", "incomplete":
		return true
	}
	switch parsed.Get("response.status").Str {
	case "failed", "cancelled", "canceled", "incomplete":
		return true
	}
	return false
}

func (writer *replyWriter) trackRedactionEvent(event *replyEvent) {
	for _, line := range event.lines {
		if value, found := strings.CutPrefix(line, "event:"); found && strings.TrimSpace(value) == "error" {
			writer.memoryFailed = true
			return
		}
	}
	if len(event.data) == 0 {
		return
	}
	if string(event.data) == "[DONE]" {
		writer.memoryComplete = true
		return
	}
	if !gjson.ValidBytes(event.data) || failedRedactionReply(event.data) {
		writer.memoryFailed = true
		return
	}
	parsed := gjson.ParseBytes(event.data)
	switch parsed.Get("type").Str {
	case "response.completed", "message_stop":
		writer.memoryComplete = true
	}
	for _, choice := range parsed.Get("choices").Array() {
		if choice.Get("finish_reason").Str != "" {
			writer.memoryComplete = true
		}
	}
	for _, candidate := range parsed.Get("candidates").Array() {
		if candidate.Get("finishReason").Str != "" {
			writer.memoryComplete = true
		}
	}
}

func digestParts(prefix string, parts ...string) string {
	var input strings.Builder
	input.WriteString(prefix)
	for _, part := range parts {
		input.WriteString(strconv.Itoa(len(part)))
		input.WriteByte(':')
		input.WriteString(part)
	}
	return common.GenerateHMAC(input.String())
}

type privateSession struct {
	id      string
	entries map[string]*list.Element
	writes  list.List
	expires time.Time
	size    int
}

type sessionMapping struct {
	marker string
	entry  placeholderEntry
}

type redactionMemory struct {
	mu       sync.Mutex
	sessions map[string]*list.Element
	order    list.List
	size     int
	timer    *time.Timer
}

var sessionMemory = redactionMemory{sessions: make(map[string]*list.Element)}

func (memory *redactionMemory) expire(now time.Time) {
	for oldest := memory.order.Front(); oldest != nil; oldest = memory.order.Front() {
		session := oldest.Value.(*privateSession)
		if memory.size <= maxHistorySize && len(memory.sessions) <= 2048 && now.Before(session.expires) {
			break
		}
		delete(memory.sessions, session.id)
		memory.order.Remove(oldest)
		memory.size -= session.size
	}
}

func (memory *redactionMemory) sweep() {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	memory.expire(time.Now())
	if first := memory.order.Front(); first != nil {
		memory.timer.Reset(time.Until(first.Value.(*privateSession).expires))
	} else {
		memory.timer = nil
	}
}

func (memory *redactionMemory) lookup(scope string, pending map[string]placeholderEntry) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	memory.expire(time.Now())
	if item := memory.sessions[scope]; item != nil {
		for marker, element := range item.Value.(*privateSession).entries {
			pending[marker] = element.Value.(sessionMapping).entry
		}
	}
}

func (memory *redactionMemory) remember(scope string, entries map[string]placeholderEntry) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	now := time.Now()
	memory.expire(now)
	item := memory.sessions[scope]
	if item == nil {
		item = memory.order.PushBack(&privateSession{id: scope, entries: make(map[string]*list.Element)})
		memory.sessions[scope] = item
	}
	session := item.Value.(*privateSession)
	memory.size -= session.size
	for marker, entry := range entries {
		if saved := session.entries[marker]; saved != nil {
			if saved.Value.(sessionMapping).entry.value == entry.value {
				session.writes.MoveToBack(saved)
			}
			continue
		}
		entry.history, entry.late, entry.attempt = true, false, 0
		cost := entrySize(marker, entry)
		if cost > maxSessionSize {
			continue
		}
		for len(session.entries) >= maxSessionEntries || session.size+cost > maxSessionSize {
			oldest := session.writes.Remove(session.writes.Front()).(sessionMapping)
			delete(session.entries, oldest.marker)
			session.size -= entrySize(oldest.marker, oldest.entry)
		}
		session.entries[marker] = session.writes.PushBack(sessionMapping{marker, entry})
		session.size += cost
	}
	memory.size += session.size
	session.expires = now.Add(redactionTTL)
	memory.order.MoveToBack(item)
	memory.expire(now)
	if memory.timer == nil {
		memory.timer = time.AfterFunc(redactionTTL, memory.sweep)
	}
}

func entrySize(marker string, entry placeholderEntry) int {
	return len(marker) + len(entry.value) + len(entry.kind) + 128
}

func (plan *Plan) rememberReply(attempt int) {
	if plan == nil || plan.redactor == nil || plan.redactSession == "" || plan.dryRun {
		return
	}
	scopes := make(map[string]map[string]placeholderEntry)
	plan.restoreMu.RLock()
	for marker, entry := range plan.restoreValues {
		if entry.scope == "" || entry.history || entry.late && entry.attempt != attempt {
			continue
		}
		if scopes[entry.scope] == nil {
			scopes[entry.scope] = make(map[string]placeholderEntry)
		}
		scopes[entry.scope][marker] = entry
	}
	plan.restoreMu.RUnlock()
	for scope, entries := range scopes {
		sessionMemory.remember(scope, entries)
	}
}

func (plan *Plan) configureRedaction(ctx context.Context, transform *jsplugin.TransformContext, call Call, pending map[string]placeholderEntry) error {
	config := gjson.ParseBytes(transform.Config)
	preserve := config.Get("preserveKeyFormat").Bool()
	imageMarkers := config.Get("imageOCR").Bool() && config.Get("imageMarkers").Bool()
	if preserve || imageMarkers || len(pending) != 0 || plan.hasShapes() {
		transform.ProtectedSpans = func(text string) []jsplugin.GuardSpan {
			return plan.protectedValues(text, pending, call.Attempt)
		}
	}
	if call.Stage != StageIngress {
		return nil
	}
	transform.Filtered = redactionStats.filtered
	threshold := 0.8
	if value := config.Get("modelThreshold"); value.Exists() {
		threshold = value.Float()
		if value.Type != gjson.Number || threshold < 0.5 || threshold > 0.99 {
			return errors.New("invalid Guard threshold")
		}
	}
	transform.GuardBatch = func(texts []string) ([][]jsplugin.GuardSpan, error) {
		batch, err := astrlinkguard.FindBatch(ctx, texts, threshold)
		if errors.Is(err, astrlinkguard.ErrNotInstalled) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		result := make([][]jsplugin.GuardSpan, len(texts))
		for index, spans := range batch {
			result[index] = guardUTF16(texts[index], spans)
		}
		return result, nil
	}
	transform.AstrLinkGuard = func(text string) ([]jsplugin.GuardSpan, error) {
		batch, err := transform.GuardBatch([]string{text})
		if err != nil || batch == nil {
			return nil, err
		}
		return batch[0], nil
	}
	tokenID := 0
	if call.Token != nil {
		tokenID = call.Token.ID
	}
	identity := digestParts("newrouter-redact:v2", strconv.Itoa(call.User.ID), strconv.Itoa(tokenID), transform.Instance.ID)
	scope := ""
	if config.Get("sessionMemory").Bool() && !plan.dryRun && plan.redactSession != "" && call.User.ID > 0 && tokenID > 0 && transform.Instance.ID != "" {
		scope = digestParts(identity, plan.redactSession, string(transform.Config))
		sessionMemory.lookup(scope, pending)
		identity = scope
		transform.KnownSpans = func(text string) []jsplugin.GuardSpan {
			return knownValues(text, pending, scope)
		}
	}
	transform.Placeholder = func(kind, value string) (string, error) {
		return stagePlaceholder(kind, value, identity, scope, pending, preserve)
	}
	if imageMarkers {
		transform.ImagePlaceholder = func(kind, value string) (string, error) {
			return stageImagePlaceholder(kind, value, identity, scope, pending)
		}
	}
	return nil
}
