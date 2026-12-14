package claudecode

import (
	"encoding/base64"
	"errors"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider/assemble"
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
	attach := assemble.Attacher{Session: c.Session.Key, TurnSeq: turn, ItemSeq: item, Batch: b}
	for position, part := range blocks {
		if kind, ok := attachmentKind(part); ok {
			v, err := inline(kind, part)
			attach.Add(fmt.Sprintf("attachment:%d:%d:%d", turn, item, position), v, err)
		}
	}
}

func inline(kind model.AttachmentKind, part block) (model.Attachment, error) {
	if part.Source == nil {
		return model.Attachment{}, errors.New("attachment without a source")
	}
	var data []byte
	switch part.Source.Type {
	case "base64":
		decoded, err := base64.StdEncoding.DecodeString(part.Source.Data)
		if err != nil {
			return model.Attachment{}, errors.New("invalid base64 attachment data")
		}
		data = decoded
	case "text":
		data = []byte(part.Source.Data)
	default:
		return model.Attachment{}, assemble.Unsupported("unsupported attachment source %q", part.Source.Type)
	}
	v := assemble.Attachment(kind, part.Source.MediaType, data)
	if part.Title != "" {
		v.Name = new(part.Title)
	}
	return v, nil
}
