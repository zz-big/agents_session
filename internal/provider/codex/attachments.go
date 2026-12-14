package codex

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

var errNotInline = fmt.Errorf("image is not an inline base64 data URL: %w", errors.ErrUnsupported)

func dataURL(value string) (string, []byte, error) {
	rest, ok := strings.CutPrefix(value, "data:")
	if !ok {
		return "", nil, errNotInline
	}
	header, payload, ok := strings.Cut(rest, ",")
	media, encoding, _ := strings.Cut(header, ";")
	if !ok || encoding != "base64" {
		return "", nil, errNotInline
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", nil, errors.New("invalid base64 image data")
	}
	return media, data, nil
}

func (c *checkpoint) inputImages(content json.RawMessage, offset int64, b *model.Batch) []model.Attachment {
	var parts []object
	if json.Unmarshal(content, &parts) != nil {
		return nil
	}
	var images []model.Attachment
	for position, part := range parts {
		if str(part["type"]) != "input_image" {
			continue
		}
		media, data, err := dataURL(str(part["image_url"]))
		if err != nil {
			b.Diagnostics = append(b.Diagnostics, assemble.AttachmentDiagnostic("image:"+strconv.FormatInt(offset, 10)+":"+strconv.Itoa(position), err))
			continue
		}
		v := assemble.Attachment(model.AttachmentImage, media, data)
		v.Session, v.Index = c.Session.Key, len(images)
		images = append(images, v)
	}
	return images
}

func (c *checkpoint) userImages(content json.RawMessage, offset int64, b *model.Batch) {
	if images := c.inputImages(content, offset, b); len(images) > 0 {
		c.PendingImagesAt, c.pendingImages = &offset, images
	}
}

func (c *checkpoint) attachPending(at linefile.Location, added []model.Item, b *model.Batch) bool {
	for _, item := range added {
		if item.Kind != model.ItemUserMessage {
			continue
		}
		for _, v := range c.takePendingImages(at, b) {
			v.TurnSeq, v.ItemSeq = item.TurnSeq, item.Seq
			b.Attachments = append(b.Attachments, v)
		}
		return true
	}
	return false
}

func (c *checkpoint) takePendingImages(at linefile.Location, b *model.Batch) []model.Attachment {
	offset := *c.PendingImagesAt
	images := c.pendingImages
	c.PendingImagesAt, c.pendingImages = nil, nil
	if images != nil {
		return images
	}
	line, err := at.LineAt(offset)
	var r record
	if err == nil && json.Unmarshal(line, &r) != nil {
		err = errRollout
	}
	if err != nil {
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: "image:" + strconv.FormatInt(offset, 10), Code: model.DiagnosticBadRecord, Message: "rereading the user message with images: " + err.Error()})
		return nil
	}
	return c.inputImages(obj(r.Payload)["content"], offset, &model.Batch{})
}

const recentResultLimit = 8

func (c *checkpoint) rememberResults(calls []model.ToolCall) {
	for _, call := range calls {
		if call.NativeID == nil || call.ResultItemSeq == nil {
			continue
		}
		c.RecentResults = append(c.RecentResults, toolResult{ID: *call.NativeID, Turn: call.TurnSeq, ItemSeq: *call.ResultItemSeq})
		if len(c.RecentResults) > recentResultLimit {
			c.RecentResults = c.RecentResults[len(c.RecentResults)-recentResultLimit:]
		}
	}
}

func (c *checkpoint) toolImages(callID string, output json.RawMessage, offset int64, b *model.Batch) {
	if callID == "" {
		return
	}
	for _, result := range c.RecentResults {
		if result.ID != callID {
			continue
		}
		for _, v := range c.inputImages(output, offset, b) {
			v.TurnSeq, v.ItemSeq = result.Turn, result.ItemSeq
			b.Attachments = append(b.Attachments, v)
		}
		return
	}
}

func awaitsUserMessage(recordType string, o object) bool {
	if recordType == "event_msg" {
		return str(o["type"]) == "item_completed" && str(obj(o["item"])["type"]) == "UserMessage"
	}
	return recordType == "response_item" && str(o["type"]) == "message" && str(o["role"]) == "developer"
}
