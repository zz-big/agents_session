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

func (c *checkpoint) inputImages(content json.RawMessage, offset int64, report bool) []model.Attachment {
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
			if report {
				c.DiagnoseAttachment("image:"+strconv.FormatInt(offset, 10)+":"+strconv.Itoa(position), err)
			}
			continue
		}
		images = append(images, assemble.Attachment(model.AttachmentImage, media, data))
	}
	return images
}

func (c *checkpoint) userImages(content json.RawMessage, offset int64) {
	if images := c.inputImages(content, offset, true); len(images) > 0 {
		c.PendingImagesAt, c.pendingImages = &offset, images
	}
}

func (c *checkpoint) attachPending(at linefile.Location, seq, item int) {
	attach := c.Attacher(seq, item)
	for _, v := range c.takePendingImages(at) {
		attach.Add("", v, nil)
	}
}

func (c *checkpoint) takePendingImages(at linefile.Location) []model.Attachment {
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
		c.Diagnose("image:"+strconv.FormatInt(offset, 10), model.DiagnosticBadRecord, "rereading the user message with images: "+err.Error())
		return nil
	}
	return c.inputImages(obj(r.Payload)["content"], offset, false)
}

const recentResultLimit = 8

func (c *checkpoint) rememberResult(id string, turn, item int) {
	c.RecentResults = append(c.RecentResults, toolResult{ID: id, Turn: turn, ItemSeq: item})
	if len(c.RecentResults) > recentResultLimit {
		c.RecentResults = c.RecentResults[len(c.RecentResults)-recentResultLimit:]
	}
}

func (c *checkpoint) toolImages(callID string, output json.RawMessage, offset int64) {
	if callID == "" {
		return
	}
	for _, result := range c.RecentResults {
		if result.ID != callID {
			continue
		}
		if view := c.OutputImages.View; view != nil && *view == result {
			c.OutputImages = outputImages{}
		}
		attach := c.Attacher(result.Turn, result.ItemSeq)
		for _, v := range c.inputImages(output, offset, true) {
			attach.Add("", v, nil)
		}
		return
	}
	view, items := c.OutputImages.View, c.OutputImages.Items
	c.OutputImages = outputImages{}
	if view == nil || items != 1 {
		return
	}
	if images := c.inputImages(output, offset, true); len(images) == 1 {
		c.Attacher(view.Turn, view.ItemSeq).Add("", images[0], nil)
	}
}

func (c *checkpoint) generatedImage(offset int64, turn, item int, o object) {
	attach, key := c.Attacher(turn, item), "image:"+strconv.FormatInt(offset, 10)
	payload := str(o["result"])
	if payload == "" {
		if str(o["fileId"]) != "" {
			attach.Add(key, model.Attachment{}, assemble.Unsupported("generated image is a remote file reference"))
		}
		return
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		err = errors.New("invalid base64 image data")
	}
	image := assemble.Attachment(model.AttachmentImage, assemble.MediaType(str(o["savedPath"])), data)
	attach.Add(key, image, err)
}

func awaitsUserMessage(recordType string, o object) bool {
	if recordType == "event_msg" {
		return str(o["type"]) == "item_completed" && str(obj(o["item"])["type"]) == "UserMessage"
	}
	return recordType == "response_item" && str(o["type"]) == "message" && str(o["role"]) == "developer"
}
