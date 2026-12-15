package pluginkit

import (
	"errors"

	"github.com/MoeForge/moejs"
)

func addRedactionUtils(utilities map[string]moejs.Value, runtime *moejs.Runtime, current func() *runtimeCall) {
	for _, name := range []string{"astrlinkGuardBatch", "knownSpans", "protectedSpans", "ocrLines", "coverLines", "imageSpan", "filtered"} {
		arity := 1
		if name == "coverLines" {
			arity = 2
		} else if name == "imageSpan" {
			arity = 5
		}
		utilities[name] = runtime.Function(name, arity, func(realm *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			call := current()
			if call == nil || call.transform == nil || call.hook != call.transform.Stage || call.hook != "ingress" && !(call.hook == "egress" && name == "protectedSpans") {
				return moejs.Undefined(), realm.TypeError("utils.%s is unavailable in this hook", name)
			}
			return call.transform.redactionUtility(realm, name, args)
		})
	}
}

func (transform *TransformContext) redactionUtility(realm *moejs.Realm, name string, args []moejs.Value) (moejs.Value, error) {
	argument := moejs.Arg(args, 0)
	switch name {
	case "astrlinkGuardBatch":
		if transform.GuardBatch == nil && transform.AstrLinkGuard == nil {
			return moejs.Null(), nil
		}
		exported, err := realm.ToGoStrict(argument)
		if err != nil {
			return moejs.Undefined(), err
		}
		items, ok := exported.([]any)
		if !ok || len(items) > 4096 {
			return moejs.Undefined(), realm.TypeError("invalid Guard batch")
		}
		texts := make([]string, len(items))
		for index, value := range items {
			if texts[index], ok = value.(string); !ok {
				return moejs.Undefined(), realm.TypeError("Guard inputs must be strings")
			}
		}
		var batch [][]GuardSpan
		if transform.GuardBatch != nil {
			batch, err = transform.GuardBatch(texts)
		} else {
			batch = make([][]GuardSpan, len(texts))
			for index, text := range texts {
				batch[index], err = transform.AstrLinkGuard(text)
				if err != nil || batch[index] == nil {
					return moejs.Null(), err
				}
			}
		}
		if err != nil || batch == nil {
			return moejs.Null(), err
		}
		if len(batch) != len(texts) {
			return moejs.Undefined(), errors.New("unexpected Guard batch length")
		}
		result := make([]any, len(batch))
		for index, spans := range batch {
			result[index] = guardResult(spans)
		}
		return realm.FromGo(result)
	case "knownSpans", "protectedSpans", "filtered":
		if !argument.IsString() {
			return moejs.Undefined(), realm.TypeError("utils.%s requires a string", name)
		}
		text := argument.AsString().GoString()
		if name == "filtered" {
			if transform.Filtered != nil {
				transform.Filtered(text)
			}
			return moejs.Undefined(), nil
		}
		find := transform.KnownSpans
		if name == "protectedSpans" {
			find = transform.ProtectedSpans
		}
		if find == nil {
			return realm.FromGo([]any{})
		}
		spans := find(text)
		if len(spans) > 4096 {
			return moejs.Undefined(), errors.New("too many private value matches")
		}
		return realm.FromGo(guardResult(spans))
	case "imageSpan":
		if transform.ImageSpan == nil {
			break
		}
		var bounds [4]int
		for index := range bounds {
			value, ok := moejs.Arg(args, index).IsInt32()
			if !ok || value < 0 {
				return moejs.Undefined(), realm.TypeError("invalid OCR span")
			}
			bounds[index] = int(value)
		}
		marker := moejs.Arg(args, 4)
		if !marker.IsString() || bounds[2] >= bounds[3] {
			return moejs.Undefined(), realm.TypeError("invalid OCR marker")
		}
		return moejs.Undefined(), transform.ImageSpan(bounds[0], bounds[1], bounds[2], bounds[3], marker.AsString().GoString())
	case "ocrLines", "coverLines":
		index, ok := argument.IsInt32()
		if !ok || index < 0 {
			return moejs.Undefined(), realm.TypeError("expected an image index")
		}
		if name == "ocrLines" {
			if transform.OCRLines == nil {
				return moejs.Null(), nil
			}
			lines, err := transform.OCRLines(int(index))
			if err != nil || lines == nil {
				return moejs.Null(), err
			}
			return realm.FromGo(lines)
		}
		if transform.CoverLines != nil {
			exported, err := realm.ToGoStrict(moejs.Arg(args, 1))
			if err != nil {
				return moejs.Undefined(), err
			}
			items, ok := exported.([]any)
			if !ok || len(items) == 0 || len(items) > 256 {
				return moejs.Undefined(), realm.TypeError("invalid OCR selections")
			}
			lines := make([]int, len(items))
			for position, value := range items {
				line, valid := value.(int64)
				if !valid || line < 0 || line >= 256 {
					return moejs.Undefined(), realm.TypeError("invalid OCR line index")
				}
				lines[position] = int(line)
			}
			return moejs.Undefined(), transform.CoverLines(int(index), lines)
		}
	}
	return moejs.Undefined(), realm.TypeError("utils.%s is unavailable in this hook", name)
}

func guardResult(spans []GuardSpan) []any {
	items := make([]any, len(spans))
	for index, span := range spans {
		items[index] = map[string]any{"start": span.Start, "end": span.End, "label": span.Label, "score": span.Score}
	}
	return items
}
