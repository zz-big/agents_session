package filesource

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"

	"asx/internal/model"
)

var ErrDigestMismatch = errors.New("attachment content does not match its digest")

func IsSHA256(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func ReadAttachment(path, name string, kind model.AttachmentKind, mediaType, digest string) (model.Attachment, error) {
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
	if sum := sha256.Sum256(data); digest != "" && hex.EncodeToString(sum[:]) != digest {
		return model.Attachment{}, ErrDigestMismatch
	}
	a.Data, a.Bytes = data, int64(len(data))
	return a, nil
}
