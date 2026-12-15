package requestplugin

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"

	"new-router/common"
	"new-router/pkg/jsplugin"
	"new-router/pkg/ppocr"
	"new-router/pkg/requestpatch"
	"new-router/relaykit/types"

	"github.com/tidwall/gjson"
)

const (
	maxOCRImages = 4
	maxOCRBytes  = 16 << 20
)

var (
	errOCRLimit     = errors.New("image redaction exceeds the image count or size limit")
	errOCRUnchecked = errors.New("image redaction requires a checked inline image")
	imageAlphabet   = base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)
)

func stageImagePlaceholder(kind, value, identity, scope string, pending map[string]placeholderEntry) (string, error) {
	if !placeholderKind.MatchString(kind) || value == "" || len(value) > maxPlaceholderValue {
		return "", errors.New("invalid image placeholder category or size")
	}
	digest := digestParts("newrouter-redact:image", identity, kind, value)
	raw, err := hex.DecodeString(digest[:16])
	if err != nil {
		return "", err
	}
	marker := "NR" + imageAlphabet.EncodeToString(raw)
	return registerPlaceholder(pending, marker, placeholderEntry{kind: kind, value: value, scope: scope, shaped: true})
}

type redactionImages struct {
	ctx         context.Context
	plan        *Plan
	instance    string
	attachments *callMedia
	documents   map[int]*ppocr.Document
	spans       map[int]map[int][]ppocr.Span
	spanCount   int
	digests     map[int][32]byte
	outputBytes int
	patches     []requestpatch.Operation
}

func (plan *Plan) configureRedactionImages(ctx context.Context, transform *jsplugin.TransformContext, call Call, media []inlineMedia, attachments *callMedia) (*redactionImages, error) {
	if !gjson.GetBytes(transform.Config, "imageOCR").Bool() {
		return nil, nil
	}
	instance := transform.Instance.ID
	if call.Stage == StageIngress {
		delete(plan.redactImages, instance)
	}
	if !validImageReferences(gjson.ParseBytes(attachments.view), media, call.Format == types.RelayFormatOpenAIImage, 0) {
		return nil, errOCRUnchecked
	}
	var count, size int
	for index, item := range media {
		if mediaKind(item.mime, item.filename) != "image" {
			continue
		}
		count++
		size += item.size()
		if count > maxOCRImages || item.size() > ppocr.MaxImageBytes || size > maxOCRBytes {
			return nil, errOCRLimit
		}
		if call.Stage == StageEgress {
			data, err := decodeOCRImage(item)
			if err != nil || !plan.redactImages[instance][sha256.Sum256(data)] {
				return nil, errOCRUnchecked
			}
			attachments.mark(mediaRef(index), attachmentChecked, "")
		}
	}
	if call.Stage != StageIngress || count == 0 {
		return nil, nil
	}
	images := &redactionImages{
		ctx: ctx, plan: plan, instance: instance, attachments: attachments,
		documents: make(map[int]*ppocr.Document, count), digests: make(map[int][32]byte, count), outputBytes: size,
	}
	transform.OCRLines = images.lines
	transform.CoverLines = images.cover
	if gjson.GetBytes(transform.Config, "imageMarkers").Bool() {
		images.spans = make(map[int]map[int][]ppocr.Span)
		transform.ImageSpan = images.addSpan
	}
	return images, nil
}

func validImageReferences(value gjson.Result, media []inlineMedia, imageRequest bool, depth int) bool {
	if depth > 128 {
		return false
	}
	validRef := func(ref gjson.Result) bool {
		if ref.IsObject() {
			ref = ref.Get("url")
		}
		index, ok := parseMediaRef(ref.Str)
		return ok && index < len(media) && mediaKind(media[index].mime, media[index].filename) == "image"
	}
	if value.IsObject() {
		switch value.Get("type").Str {
		case "input_image", "image_url":
			if !validRef(value.Get("image_url")) || value.Get("file_id").Str != "" {
				return false
			}
		case "image":
			if source := value.Get("source"); source.Exists() && (!validRef(source.Get("data")) || source.Get("url").Str != "") {
				return false
			}
		}
	}
	valid := true
	value.ForEach(func(key, child gjson.Result) bool {
		switch key.Str {
		case "inlineData", "inline_data":
			mime, alternate := child.Get("mimeType").Str, child.Get("mime_type").Str
			if mime != "" && alternate != "" && !strings.EqualFold(mime, alternate) {
				valid = false
			} else if mediaKind(mime, "") == "image" || mediaKind(alternate, "") == "image" || (mime == "" && alternate == "" && child.Get("data").Exists()) {
				valid = validRef(child.Get("data"))
			}
		case "image", "images", "mask":
			if imageRequest && depth == 0 && child.Type != gjson.Null {
				for _, item := range child.Array() {
					if !validRef(item) && !validRef(item.Get("image_url")) {
						valid = false
						break
					}
				}
			}
		}
		if valid && (child.IsObject() || child.IsArray()) {
			valid = validImageReferences(child, media, imageRequest, depth+1)
		}
		return valid
	})
	return valid
}

func decodeOCRImage(item inlineMedia) ([]byte, error) {
	encoding := base64.StdEncoding
	if !strings.HasSuffix(item.data, "=") {
		encoding = base64.RawStdEncoding
	}
	data, err := encoding.DecodeString(item.data)
	if err != nil || len(data) == 0 || len(data) > ppocr.MaxImageBytes {
		return nil, errOCRUnchecked
	}
	return data, nil
}

func (images *redactionImages) lines(index int) ([]string, error) {
	if index < 0 || index >= len(images.attachments.media) {
		return nil, errOCRUnchecked
	}
	item := images.attachments.media[index]
	if _, read := images.digests[index]; read || mediaKind(item.mime, item.filename) != "image" {
		return nil, errOCRUnchecked
	}
	data, err := decodeOCRImage(item)
	if err != nil {
		return nil, err
	}
	document, err := ppocr.Read(images.ctx, data)
	if err != nil {
		images.attachments.mark(mediaRef(index), attachmentUnchecked, uncheckedUnreadable)
		return nil, err
	}
	images.documents[index] = document
	redactionStats.image()
	images.digests[index] = sha256.Sum256(data)
	images.attachments.mark(mediaRef(index), attachmentChecked, "")
	return document.Lines(), nil
}

func (images *redactionImages) addSpan(index, line, start, end int, marker string) error {
	if images.documents[index] == nil || line < 0 || line >= 256 || images.spanCount >= maxPlaceholderCount {
		return errOCRLimit
	}
	if images.spans[index] == nil {
		images.spans[index] = make(map[int][]ppocr.Span)
	}
	images.spanCount++
	images.spans[index][line] = append(images.spans[index][line], ppocr.Span{Start: start, End: end, Marker: marker})
	return nil
}

func (images *redactionImages) cover(index int, lines []int) error {
	document := images.documents[index]
	if document == nil || len(lines) == 0 {
		return errOCRUnchecked
	}
	data, err := document.RedactSpans(images.ctx, lines, images.spans[index])
	if err != nil {
		return err
	}
	item := images.attachments.media[index]
	images.outputBytes += len(data) - item.size()
	if images.outputBytes > maxOCRBytes {
		return errOCRLimit
	}
	payload := base64.StdEncoding.EncodeToString(data)
	if item.mimePath == "" {
		payload = "data:image/png;base64," + payload
	}
	value, err := common.Marshal(payload)
	if err != nil {
		return err
	}
	images.patches = append(images.patches, requestpatch.Operation{Op: "replace", Path: item.path, Value: value})
	if item.mimePath != "" && item.mime != "image/png" {
		images.patches = append(images.patches, requestpatch.Operation{Op: "replace", Path: item.mimePath, Value: []byte(`"image/png"`)})
	}
	images.digests[index] = sha256.Sum256(data)
	delete(images.documents, index)
	images.attachments.markRewritten(mediaRef(index))
	redactionStats.covered(len(lines))
	return nil
}

func (images *redactionImages) operations() ([]requestpatch.Operation, error) {
	if images == nil {
		return nil, nil
	}
	if err := images.ctx.Err(); err != nil {
		return nil, err
	}
	approved := make(map[[32]byte]bool, len(images.digests))
	for index, item := range images.attachments.media {
		if mediaKind(item.mime, item.filename) == "image" {
			digest, checked := images.digests[index]
			if !checked {
				return nil, errOCRUnchecked
			}
			approved[digest] = true
		}
	}
	if images.plan.redactImages == nil {
		images.plan.redactImages = make(map[string]map[[32]byte]bool)
	}
	images.plan.redactImages[images.instance] = approved
	return images.patches, nil
}
