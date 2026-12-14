package requestplugin

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	maxWaitingFrames = 128
	maxWaitingBytes  = 256 << 10
)

type streamRestorer struct {
	replyRestorer
	queue []*restoreFrame
	bytes int
	tails map[string]restoreTail
}

type restoreFrame struct {
	event   *replyEvent
	data    []byte
	waiting int
}

type restoreTail struct {
	frame  *restoreFrame
	path   string
	prefix string
	tail   string
}

var partialToken = regexp.MustCompile(`^\{\{NR_[A-Z][A-Z0-9_]{0,23}(_[0-9a-f]{0,16}|_[0-9a-f]{16}\})?$`)

func placeholderTail(text string) string {
	suffix := text[max(0, len(text)-48):]
	if start := strings.LastIndex(suffix, "{{"); start >= 0 {
		candidate := suffix[start:]
		if strings.HasPrefix("{{NR_", candidate) || partialToken.MatchString(candidate) {
			return candidate
		}
	}
	if strings.HasSuffix(text, "{") {
		return "{"
	}
	return ""
}

func (writer *replyWriter) restoring() bool {
	if writer.restore != nil {
		return true
	}
	plan, attempt := writer.check.plan, writer.check.call.Attempt
	if !plan.hasPlaceholders(attempt) {
		return false
	}
	writer.restore = &streamRestorer{replyRestorer: replyRestorer{plan: plan, attempt: attempt}, tails: make(map[string]restoreTail)}
	if writer.capture != nil {
		writer.capture.manual.Store(true)
	}
	return true
}

func (writer *replyWriter) ping(block []byte) {
	if writer.restoring() && writer.capture != nil {
		writer.capture.keep(block)
	}
	writer.out(block)
}

func (writer *replyWriter) deliver(event *replyEvent, data []byte) {
	socket := writer.socket != nil
	if !writer.restoring() {
		writer.out(event.render(data, socket))
		return
	}
	if writer.capture != nil {
		if socket {
			writer.capture.event(data)
		} else {
			writer.capture.keep(event.render(data, false))
		}
	}
	restore := writer.restore
	frame := &restoreFrame{event: event, data: data}
	if (len(restore.tails) != 0 || bytes.ContainsAny(data, "{\\")) && gjson.ValidBytes(data) {
		for _, field := range restoreFields(writer.format, data, true) {
			restore.field(frame, field)
		}
	}
	if frame.waiting == 0 && len(restore.queue) == 0 {
		writer.out(event.render(frame.data, socket))
		return
	}
	restore.queue = append(restore.queue, frame)
	restore.bytes += len(event.raw) + len(frame.data)
	if len(restore.queue) >= maxWaitingFrames || restore.bytes >= maxWaitingBytes {
		writer.flushRestores()
		return
	}
	for len(restore.queue) > 0 && restore.queue[0].waiting == 0 {
		released := restore.queue[0]
		restore.queue[0] = nil
		restore.queue = restore.queue[1:]
		restore.bytes -= len(released.event.raw) + len(released.data)
		writer.out(released.event.render(released.data, socket))
	}
}

func (restore *streamRestorer) field(frame *restoreFrame, field restoreField) {
	text := field.text
	previous, continuing := restore.tails[field.lane]
	if continuing {
		text = previous.tail + text
	}
	var tail string
	if field.lane != "" {
		tail = placeholderTail(text)
	}
	prefix := restore.text(text[:len(text)-len(tail)], field.escaped)
	if continuing {
		changed, err := sjson.SetBytes(previous.frame.data, previous.path, previous.prefix)
		if err != nil {
			return
		}
		if previous.frame != frame {
			restore.bytes += len(changed) - len(previous.frame.data)
		}
		previous.frame.data = changed
		previous.frame.waiting--
		delete(restore.tails, field.lane)
	}
	if replacement := prefix + tail; replacement != field.text {
		if changed, err := sjson.SetBytes(frame.data, field.path, replacement); err == nil {
			frame.data = changed
		}
	}
	if tail != "" {
		frame.waiting++
		restore.tails[field.lane] = restoreTail{frame: frame, path: field.path, prefix: prefix, tail: tail}
	}
}

func (writer *replyWriter) flushRestores() {
	if restore := writer.restore; restore != nil {
		for _, frame := range restore.queue {
			writer.out(frame.event.render(frame.data, writer.socket != nil))
		}
		restore.queue, restore.bytes = nil, 0
		clear(restore.tails)
	}
}
