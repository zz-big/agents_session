package codex

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"

	"asx/internal/model"
)

func dataURL(value string) (string, []byte, bool) {
	rest, ok := strings.CutPrefix(value, "data:")
	if !ok {
		return "", nil, false
	}
	header, payload, ok := strings.Cut(rest, ",")
	media, encoding, _ := strings.Cut(header, ";")
	if !ok || encoding != "base64" {
		return "", nil, false
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", nil, false
	}
	if media == "" {
		media = "application/octet-stream"
	}
	return media, data, true
}

func (c *checkpoint) inputImages(content json.RawMessage, b *model.Batch) []model.Attachment {
	var parts []object
	if json.Unmarshal(content, &parts) != nil {
		return nil
	}
	var images []model.Attachment
	for position, part := range parts {
		if str(part["type"]) != "input_image" {
			continue
		}
		media, data, ok := dataURL(str(part["image_url"]))
		if !ok {
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: "image:" + strconv.FormatInt(c.offset, 10) + ":" + strconv.Itoa(position), Code: model.DiagnosticUnsupportedAttachment, Message: "image is not an inline base64 data URL"})
			continue
		}
		v := model.Attachment{Session: c.Session.Key, Index: len(images), Kind: model.AttachmentImage, MediaType: media, Bytes: int64(len(data))}
		if v.Bytes <= model.MaxAttachmentBytes {
			v.Data = data
		}
		images = append(images, v)
	}
	return images
}

func (c *checkpoint) userImages(content json.RawMessage, b *model.Batch) {
	if images := c.inputImages(content, b); len(images) > 0 {
		c.Pending = &pendingImages{Offset: c.offset, Images: images}
	}
}

func (c *checkpoint) attachPending(added []model.Item, b *model.Batch) bool {
	for _, item := range added {
		if item.Kind != model.ItemUserMessage {
			continue
		}
		for _, v := range c.Pending.Images {
			v.TurnSeq, v.ItemSeq = item.TurnSeq, item.Seq
			b.Attachments = append(b.Attachments, v)
		}
		c.Pending = nil
		return true
	}
	return false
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

func (c *checkpoint) toolImages(callID string, output json.RawMessage, b *model.Batch) {
	if callID == "" {
		return
	}
	for _, result := range c.RecentResults {
		if result.ID != callID {
			continue
		}
		for _, v := range c.inputImages(output, b) {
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
