package filesource

import (
	"io"
	"os"

	"asx/internal/model"
)

func ReadAttachment(path, name string, kind model.AttachmentKind, mediaType string) (model.Attachment, error) {
	f, err := os.Open(path)
	if err != nil {
		return model.Attachment{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return model.Attachment{}, err
	}
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	a := model.Attachment{Kind: kind, MediaType: mediaType, Bytes: info.Size()}
	if name != "" {
		a.Name = &name
	}
	if a.Bytes > model.MaxAttachmentBytes {
		return a, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, model.MaxAttachmentBytes))
	if err != nil {
		return model.Attachment{}, err
	}
	a.Data, a.Bytes = data, int64(len(data))
	return a, nil
}
