package claudecode

import (
	"encoding/base64"
	"fmt"

	"asx/internal/model"
)

func attachmentKind(part block) (model.AttachmentKind, bool) {
	switch part.Type {
	case "image":
		return model.AttachmentImage, true
	case "document":
		return model.AttachmentDocument, true
	}
	return "", false
}

func (c *checkpoint) attachments(blocks []block, turn, item int, b *model.Batch) {
	index := 0
	for position, part := range blocks {
		kind, ok := attachmentKind(part)
		if !ok {
			continue
		}
		key := fmt.Sprintf("attachment:%d:%d:%d", turn, item, position)
		if part.Source == nil {
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: key, Code: model.DiagnosticBadAttachment, Message: "attachment without a source"})
			continue
		}
		v := model.Attachment{Session: c.Session.Key, TurnSeq: turn, ItemSeq: item, Index: index, Kind: kind, MediaType: part.Source.MediaType}
		if part.Title != "" {
			v.Name = pointer(part.Title)
		}
		var data []byte
		switch part.Source.Type {
		case "base64":
			decoded, err := base64.StdEncoding.DecodeString(part.Source.Data)
			if err != nil {
				b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: key, Code: model.DiagnosticBadAttachment, Message: "invalid base64 attachment data"})
				continue
			}
			data = decoded
		case "text":
			data = []byte(part.Source.Data)
		default:
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: key, Code: model.DiagnosticUnsupportedAttachment, Message: fmt.Sprintf("unsupported attachment source %q", part.Source.Type)})
			continue
		}
		if v.MediaType == "" {
			v.MediaType = "application/octet-stream"
		}
		v.Bytes = int64(len(data))
		if v.Bytes <= model.MaxAttachmentBytes {
			v.Data = data
		}
		b.Attachments = append(b.Attachments, v)
		index++
	}
}
