package requestplugin

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"

	"new-router/common"
	"new-router/pkg/jsplugin"
	"new-router/pkg/ppocr"
	relayconstant "new-router/relay/constant"
	"new-router/relaykit/types"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func ocrScreenshot(t *testing.T) []byte {
	t.Helper()
	fontData, err := opentype.Parse(goregular.TTF)
	require.NoError(t, err)
	face, err := opentype.NewFace(fontData, &opentype.FaceOptions{Size: 35, DPI: 72})
	require.NoError(t, err)
	defer face.Close()
	canvas := image.NewRGBA(image.Rect(0, 0, 512, 160))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	writer := font.Drawer{Dst: canvas, Src: image.Black, Face: face, Dot: fixed.P(28, 54)}
	writer.DrawString("PRIVATE NOTE")
	writer.Dot = fixed.P(28, 126)
	writer.DrawString("PUBLIC LINE")
	var encoded bytes.Buffer
	require.NoError(t, jpeg.Encode(&encoded, canvas, &jpeg.Options{Quality: 95}))
	return encoded.Bytes()
}

func ocrImagePart(url string) string {
	return `{"type":"image_url","image_url":{"url":"` + url + `"}}`
}

func setupOCRInstance(t *testing.T, options string) {
	t.Helper()
	setInstances(t, `[{"id":"ocr","name":"OCR","plugin":"newrouter-redact","enabled":true,"global":true,"config":{"model":"off","imageOCR":true,`+options+`}}]`)
}

func TestNewRouterRedactOCRRoundTrip(t *testing.T) {
	if os.Getenv("PPOCR_DIR") == "" {
		t.Skip("PPOCR_DIR is required for screenshot OCR")
	}
	setupNewRouterRedact(t)
	setupOCRInstance(t, `"strictAttachments":true,"words":["PRIVATE"]`)
	before := GetRedactionStats()
	original := dataURI("image/jpeg", ocrScreenshot(t))
	body := chatBody(ocrImagePart(original))
	ctx, _ := reportContext(t, body, time.Now())
	t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	steps, records, apiErr := Ingress(ctx, types.RelayFormatOpenAI)
	require.Nil(t, apiErr, "%#v", steps)
	step := stepOf(t, steps, "ocr", StageIngress)
	require.Positive(t, step.Effects)
	require.Len(t, step.Findings, 1)
	require.Equal(t, "term", step.Findings[0].Category)
	audit, err := common.Marshal(records)
	require.NoError(t, err)
	require.NotContains(t, string(audit), "PRIVATE")
	require.NotContains(t, string(audit), "PUBLIC")
	require.NotContains(t, string(audit), "base64,")
	require.Empty(t, planOf(ctx).restoreValues)
	info := replyInfo(types.RelayFormatOpenAI, relayconstant.RelayModeChatCompletions)
	upstream, apiErr := Outbound(ctx, info, storedBody(t, ctx))
	require.Nil(t, apiErr)
	require.Nil(t, Egress(ctx, info, upstream))
	require.NotContains(t, string(upstream), original)
	url := gjson.GetBytes(upstream, "messages.0.content.1.image_url.url").Str
	encoded, ok := strings.CutPrefix(url, "data:image/png;base64,")
	require.True(t, ok)
	masked, err := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, err)
	document, err := ppocr.Read(t.Context(), masked)
	require.NoError(t, err)
	lines := document.Lines()
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], "PUBLIC")
	after := GetRedactionStats()
	require.Equal(t, before.Images+1, after.Images)
	require.Equal(t, before.CoveredLines+1, after.CoveredLines)
	claude := `{"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + base64.RawStdEncoding.EncodeToString(masked) + `"}}]}]}`
	require.Nil(t, Egress(ctx, info, []byte(claude)))
	require.NotNil(t, Egress(ctx, info, []byte(body)))
}

func TestNewRouterRedactOCRMarkers(test *testing.T) {
	if os.Getenv("PPOCR_DIR") == "" {
		test.Skip("PPOCR_DIR is required for screenshot OCR")
	}
	setupNewRouterRedact(test)
	setupOCRInstance(test, `"imageMarkers":true,"words":["PRIVATE"]`)
	source := ocrScreenshot(test)
	body := chatBody(ocrImagePart(dataURI("image/jpeg", source)))
	ctx, recorder := reportContext(test, body, time.Now())
	test.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	steps, records, apiErr := Ingress(ctx, types.RelayFormatOpenAI)
	require.Nil(test, apiErr, "%#v", steps)
	plan := planOf(ctx)
	require.Len(test, plan.restoreValues, 1)
	var marker string
	for saved, entry := range plan.restoreValues {
		require.Equal(test, "PRIVATE", entry.value)
		marker = saved
	}
	require.Regexp(test, `^NR[A-HJ-NP-Z2-9]{13}$`, marker)
	info := replyInfo(types.RelayFormatOpenAI, relayconstant.RelayModeChatCompletions)
	info.SetRequestPluginIngress(steps, records)
	finish := Reply(ctx, types.RelayFormatOpenAI, info)
	upstream, apiErr := Outbound(ctx, info, storedBody(test, ctx))
	require.Nil(test, apiErr)
	require.Nil(test, Egress(ctx, info, upstream))
	url := gjson.GetBytes(upstream, "messages.0.content.1.image_url.url").Str
	masked, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/png;base64,"))
	require.NoError(test, err)
	imageBefore, _, err := image.Decode(bytes.NewReader(source))
	require.NoError(test, err)
	after, _, err := image.Decode(bytes.NewReader(masked))
	require.NoError(test, err)
	publicInk := 0
	for row := range imageBefore.Bounds().Dy() {
		for col := range imageBefore.Bounds().Dx() {
			original, _, _, _ := imageBefore.At(col, row).RGBA()
			actual, green, blue, alpha := after.At(col, row).RGBA()
			if row >= 80 || col >= 194 {
				if original>>8 != actual>>8 {
					test.Fatalf("public text changed at %d,%d", col, row)
				}
				if row < 80 && original < 32768 {
					publicInk++
				}
			} else if col >= 30 && col < 177 && row >= 28 && row < 55 {
				if actual != green || actual != blue || alpha != 65535 {
					test.Fatalf("unexpected marker pixel at %d,%d", col, row)
				}
			}
		}
	}
	require.Greater(test, publicInk, 100)
	document, err := ppocr.Read(test.Context(), masked)
	require.NoError(test, err)
	echo := strings.Join(document.Lines(), "\n")
	require.NotContains(test, echo, "PRIVATE")
	require.Contains(test, echo, "NOTE")
	require.Contains(test, echo, "PUBLIC")
	require.True(test, strings.Contains(echo, marker), "image marker did not survive local OCR")
	writeAnswer(ctx, chatAnswer(echo))
	finish()
	require.Equal(test, strings.ReplaceAll(echo, marker, "PRIVATE"), gjson.Get(recorder.Body.String(), "choices.0.message.content").Str)
}

func TestNewRouterRedactImageMarkerScope(test *testing.T) {
	pending := make(map[string]placeholderEntry)
	const value = "PRIVATE"
	marker, err := stageImagePlaceholder("TERM", value, "scope", "scope", pending)
	require.NoError(test, err)
	same, err := stageImagePlaceholder("TERM", value, "scope", "scope", pending)
	require.NoError(test, err)
	require.Equal(test, marker, same)
	other, err := stageImagePlaceholder("TERM", value, "other", "other", make(map[string]placeholderEntry))
	require.NoError(test, err)
	require.NotEqual(test, marker, other)
	plain, err := stagePlaceholder("TERM", value, "scope", "scope", pending, false)
	require.NoError(test, err)
	require.NotEqual(test, marker, plain)
	plan := &Plan{}
	require.NoError(test, plan.commitPlaceholders(pending, Call{}))
	restore := replyRestorer{plan: plan}
	changed := marker[:len(marker)-1] + "0"
	require.Equal(test, other+" "+changed+" "+value+" "+value, restore.text(other+" "+changed+" "+marker+" "+plain, false))
	var tail string
	for index := range len(marker) {
		part, remainder := restore.replace(tail+marker[index:index+1], false, true)
		tail = remainder
		if index == len(marker)-1 {
			require.Equal(test, value, part)
		} else {
			require.Empty(test, part)
		}
	}
	require.Empty(test, tail)
	_, err = registerPlaceholder(pending, marker, placeholderEntry{value: "unrelated", scope: "scope", kind: "TERM"})
	require.ErrorIs(test, err, errMarkerConflict)
}

func TestNewRouterRedactOCRMediaAndText(t *testing.T) {
	if os.Getenv("PPOCR_DIR") == "" {
		t.Skip("PPOCR_DIR is required for screenshot OCR")
	}
	setupOCRInstance(t, `"words":["PRIVATE"]`)
	encoded := base64.StdEncoding.EncodeToString(ocrScreenshot(t))
	body := []byte(`{"contents":[{"role":"user","parts":[{"text":"PRIVATE"},{"inline_data":{"mime_type":"image/jpeg","data":"` + encoded + `"}}]}]}`)
	plan := NewPlan()
	result := plan.Run(t.Context(), Call{Stage: StageIngress, Body: body})
	require.Nil(t, result.Failed)
	require.Nil(t, result.Rejected)
	require.Contains(t, gjson.GetBytes(result.Body, "contents.0.parts.0.text").Str, "{{NR_TERM_")
	require.Equal(t, "image/png", gjson.GetBytes(result.Body, "contents.0.parts.1.inline_data.mime_type").Str)
	require.NotContains(t, string(result.Body), encoded)
	checked := plan.Run(t.Context(), Call{Stage: StageEgress, Body: result.Body})
	require.Nil(t, checked.Failed)
	require.Nil(t, checked.Rejected)
	setupOCRInstance(t, `"words":["PRIVATE"],"actions":[{"category":"term","action":"block"}]`)
	blocked := NewPlan().Run(t.Context(), Call{Stage: StageIngress, Body: body})
	require.NotNil(t, blocked.Rejected)
	require.Equal(t, "sensitive_content", blocked.Rejected.Code)
	setupOCRInstance(t, `"words":["PRIVATE"],"actions":[{"category":"term","action":"warn"}]`)
	plan = NewPlan()
	warned := plan.Run(t.Context(), Call{Stage: StageIngress, Body: body})
	require.Nil(t, warned.Failed)
	require.Nil(t, warned.Rejected)
	require.Equal(t, body, warned.Body)
	require.NotEmpty(t, warned.Record[0].Notice)
	require.Contains(t, plan.redactImages["ocr"], sha256.Sum256(ocrScreenshot(t)))
}

func TestNewRouterRedactOCRReadOnly(t *testing.T) {
	if os.Getenv("PPOCR_DIR") == "" {
		t.Skip("PPOCR_DIR is required for screenshot OCR")
	}
	source := dataURI("image/jpeg", ocrScreenshot(t))
	body := []byte(`{"images":[{"image_url":"` + source + `"}]}`)
	call := Call{Stage: StageIngress, Format: types.RelayFormatOpenAIImage, Late: true, readOnlyBody: body}
	setupOCRInstance(t, `"words":["PRIVATE"]`)
	blocked := NewPlan().Run(t.Context(), call)
	require.Nil(t, blocked.Failed)
	require.NotNil(t, blocked.Rejected)
	require.Equal(t, "redaction_read_only", blocked.Rejected.Code)
	setupOCRInstance(t, `"words":["absent"]`)
	plan := NewPlan()
	allowed := plan.Run(t.Context(), call)
	require.Nil(t, allowed.Failed)
	require.Nil(t, allowed.Rejected)
	require.Zero(t, allowed.Steps[0].Effects)
	checked := plan.Run(t.Context(), Call{Stage: StageEgress, Format: types.RelayFormatOpenAIImage, Body: body})
	require.Nil(t, checked.Failed)
	require.Nil(t, checked.Rejected)
	require.Equal(t, body, checked.Body)
}

func TestNewRouterRedactOCRFailClosed(t *testing.T) {
	setupOCRInstance(t, `"words":["PRIVATE"]`)
	t.Setenv("PPOCR_DIR", t.TempDir()+"/absent")
	source := ocrImagePart(dataURI("image/jpeg", ocrScreenshot(t)))
	for name, part := range map[string]string{
		"missing model":  source,
		"invalid image":  ocrImagePart(dataURI("image/png", []byte("broken"))),
		"bad base64":     ocrImagePart("data:image/png;base64,!?"),
		"wrong MIME":     ocrImagePart("data:application/octet-stream;base64,QQ=="),
		"remote":         ocrImagePart("https://example.org/photo.png"),
		"missing URL":    ocrImagePart(""),
		"bare payload":   ocrImagePart("QQ=="),
		"invalid source": `{"type":"image","source":{"type":"base64","data":"QQ=="}}`,
		"remote image":   `{"type":"input_image","image_url":"file:///example.png"}`,
		"invalid inline": `{"inline_data":{"mime_type":"image/jpeg"}}`,
		"ambiguous MIME": `{"inline_data":{"mime_type":"image/jpeg","mimeType":"application/octet-stream","data":"QQ=="}}`,
		"reference":      `{"type":"input_image","file_id":"file-image"}`,
		"too many":       strings.Repeat(source+",", maxOCRImages) + source,
	} {
		t.Run(name, func(t *testing.T) {
			body := []byte(chatBody(part))
			for _, stage := range []string{StageIngress, StageEgress} {
				result := NewPlan().Run(t.Context(), Call{Stage: stage, Body: body})
				require.True(t, result.Failed != nil || result.Rejected != nil, stage)
			}
		})
	}
	for _, body := range []string{`{"image":"https://example.org/photo.jpg"}`, `{"images":[{"image_url":"QQ=="}]}`, `{"mask":{"file_id":"file-image"}}`} {
		blocked := NewPlan().Run(t.Context(), Call{Stage: StageIngress, Format: types.RelayFormatOpenAIImage, Body: []byte(body)})
		require.NotNil(t, blocked.Failed)
	}
	setInstances(t, `[{"id":"ocr","name":"OCR","plugin":"newrouter-redact","enabled":true,"global":true,"config":{"model":"off"}}]`)
	body := []byte(chatBody(source))
	unchecked := NewPlan().Run(t.Context(), Call{Stage: StageIngress, Body: body})
	require.Nil(t, unchecked.Failed)
	require.Nil(t, unchecked.Rejected)
	require.Equal(t, body, unchecked.Body)
}

func TestNewRouterRedactOCRSizeLimits(t *testing.T) {
	plan := &Plan{}
	transform := jsplugin.TransformContext{Config: []byte(`{"imageOCR":true}`)}
	large := inlineMedia{mime: "image/png", data: strings.Repeat("A", base64.StdEncoding.EncodedLen(ppocr.MaxImageBytes))}
	_, err := plan.configureRedactionImages(t.Context(), &transform, Call{Stage: StageIngress}, []inlineMedia{large}, &callMedia{})
	require.ErrorIs(t, err, errOCRLimit)
	large.data = large.data[:len(large.data)-4]
	_, err = plan.configureRedactionImages(t.Context(), &transform, Call{Stage: StageIngress}, []inlineMedia{large, large, large}, &callMedia{})
	require.ErrorIs(t, err, errOCRLimit)
}

func TestNewRouterRedactOCRRequiresEveryImage(t *testing.T) {
	plan := &Plan{}
	transform := jsplugin.TransformContext{Config: []byte(`{"imageOCR":true}`), Instance: jsplugin.TransformInstance{ID: "ocr"}}
	view, media := scanMedia([]byte(chatBody(ocrImagePart("data:image/png;base64,QQ=="))))
	attachments := newCallMedia(&plan.media, view, media, nil)
	images, err := plan.configureRedactionImages(t.Context(), &transform, Call{Stage: StageIngress}, media, attachments)
	require.NoError(t, err)
	_, err = images.operations()
	require.ErrorIs(t, err, errOCRUnchecked)
	require.ErrorIs(t, transform.CoverLines(0, []int{0}), errOCRUnchecked)
	plan.redactImages = map[string]map[[32]byte]bool{"other": {sha256.Sum256([]byte("A")): true}}
	_, err = plan.configureRedactionImages(t.Context(), &transform, Call{Stage: StageEgress}, media, attachments)
	require.ErrorIs(t, err, errOCRUnchecked)
	plan.redactImages["ocr"] = plan.redactImages["other"]
	_, err = plan.configureRedactionImages(t.Context(), &transform, Call{Stage: StageEgress}, media, attachments)
	require.NoError(t, err)
	_, err = plan.configureRedactionImages(t.Context(), &transform, Call{Stage: StageIngress}, nil, &callMedia{})
	require.NoError(t, err)
	require.NotContains(t, plan.redactImages, "ocr")
}
