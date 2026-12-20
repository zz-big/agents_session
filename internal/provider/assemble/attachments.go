package assemble

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/pathutil"
)

const unknownMediaType = "application/octet-stream"

func Attachment(kind model.AttachmentKind, mediaType string, data []byte) model.Attachment {
	if mediaType == "" {
		mediaType = unknownMediaType
	}
	a := model.Attachment{Kind: kind, MediaType: mediaType, Bytes: int64(len(data))}
	if a.Bytes <= model.MaxAttachmentBytes {
		a.Data = data
	}
	return a
}

var mediaTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".pdf": "application/pdf", ".txt": "text/plain", ".md": "text/markdown", ".csv": "text/csv", ".json": "application/json",
	".doc": "application/msword", ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls": "application/vnd.ms-excel", ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt": "application/vnd.ms-powerpoint", ".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
}

func MediaType(name string) string {
	return mediaTypes[strings.ToLower(filepath.Ext(name))]
}

var documentTypes = map[string]bool{
	"application/pdf": true, "application/json": true,
	"application/msword": true, "application/vnd.ms-excel": true, "application/vnd.ms-powerpoint": true,
}

func kindOf(mediaType string) model.AttachmentKind {
	switch {
	case strings.HasPrefix(mediaType, "image/"):
		return model.AttachmentImage
	case strings.HasPrefix(mediaType, "text/"), documentTypes[mediaType],
		strings.HasPrefix(mediaType, "application/vnd.openxmlformats-officedocument."):
		return model.AttachmentDocument
	}
	return model.AttachmentFile
}

func Reference(name, pathname, mediaType string, bytes int64) (model.Attachment, error) {
	if !pathutil.IsAbs(pathname) {
		return model.Attachment{}, Unsupported("attachment path %q is not absolute", pathname)
	}
	if name == "" {
		name = path.Base(pathutil.Clean(pathname))
	}
	if mediaType == "" || mediaType == unknownMediaType {
		mediaType = MediaType(name)
	}
	if mediaType == "" {
		mediaType = unknownMediaType
	}
	return model.Attachment{Kind: kindOf(mediaType), Name: &name, MediaType: mediaType, Bytes: max(bytes, 0), Path: &pathname}, nil
}

type unsupported string

func (u unsupported) Error() string        { return string(u) }
func (u unsupported) Is(target error) bool { return target == errors.ErrUnsupported }

func Unsupported(format string, args ...any) error {
	return unsupported(fmt.Sprintf(format, args...))
}

func AttachmentDiagnostic(key string, err error) model.Diagnostic {
	code := model.DiagnosticBadAttachment
	if errors.Is(err, errors.ErrUnsupported) {
		code = model.DiagnosticUnsupportedAttachment
	}
	return model.Diagnostic{Key: key, Code: code, Message: err.Error()}
}

func NameSource(diagnostics []model.Diagnostic, ref model.SourceRef) {
	for i := range diagnostics {
		diagnostics[i].Source = ref
	}
}

type Attacher struct {
	Session model.SessionKey
	TurnSeq int
	ItemSeq int
	batch   *model.Batch
	next    int
}

func (a *Attacher) Add(key string, v model.Attachment, err error) {
	if err != nil {
		a.batch.Diagnostics = append(a.batch.Diagnostics, AttachmentDiagnostic(key, err))
		return
	}
	v.Session, v.TurnSeq, v.ItemSeq, v.Index = a.Session, a.TurnSeq, a.ItemSeq, a.next
	a.batch.Attachments = append(a.batch.Attachments, v)
	a.next++
}
