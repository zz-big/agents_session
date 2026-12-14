package assemble

import (
	"errors"
	"reflect"
	"testing"

	"asx/internal/model"
)

func TestKindOfSeparatesImagesDocumentsAndOtherFiles(t *testing.T) {
	for mediaType, want := range map[string]model.AttachmentKind{
		"image/png": model.AttachmentImage, "application/pdf": model.AttachmentDocument, "text/markdown": model.AttachmentDocument,
		MediaType("a.xlsx"): model.AttachmentDocument, "application/zip": model.AttachmentFile, "application/octet-stream": model.AttachmentFile,
	} {
		if got := KindOf(mediaType); got != want {
			t.Errorf("KindOf(%q) = %s, want %s", mediaType, got, want)
		}
	}
}

func TestMediaTypeFollowsTheExtension(t *testing.T) {
	for name, want := range map[string]string{"a.PNG": "image/png", "b.jpeg": "image/jpeg", "c.webp": "image/webp", "d.pdf": "application/pdf", "e.docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "f.exe": "", "g": ""} {
		if got := MediaType(name); got != want {
			t.Errorf("MediaType(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestReferenceKeepsTheAbsolutePathWithoutContent(t *testing.T) {
	a, err := Reference("", "/Users/me/Downloads/plan.docx", "application/octet-stream", 12)
	if err != nil || a.Kind != model.AttachmentDocument || a.Data != nil || *a.Path != "/Users/me/Downloads/plan.docx" || *a.Name != "plan.docx" || a.Bytes != 12 || a.MediaType != MediaType("plan.docx") {
		t.Fatalf("reference %+v %v", a, err)
	}
	if a, err := Reference("x.bin", "/tmp/x.bin", "", -1); err != nil || a.Kind != model.AttachmentFile || a.MediaType != "application/octet-stream" || a.Bytes != 0 {
		t.Errorf("unknown type %+v %v", a, err)
	}
	if _, err := Reference("x", "relative/x", "", 0); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("relative path: %v", err)
	}
}

func TestAttacherNumbersAddedAttachmentsAndDiagnosesFailures(t *testing.T) {
	var b model.Batch
	source := model.SourceRef{Path: "/tmp/fake.db"}
	attach := Attacher{Source: source, Session: key, TurnSeq: 2, ItemSeq: 3, Batch: &b}
	attach.Add("a:0", Attachment(model.AttachmentImage, "image/png", []byte("png")), nil)
	attach.Add("a:1", model.Attachment{}, errors.New("missing"))
	attach.Add("a:2", model.Attachment{}, Unsupported("unsupported source %q", "url"))
	attach.Add("a:3", Attachment(model.AttachmentFile, "", []byte("zip")), nil)
	if len(b.Attachments) != 2 || b.Attachments[1].Index != 1 || b.Attachments[1].Session != key || b.Attachments[1].TurnSeq != 2 || b.Attachments[1].ItemSeq != 3 {
		t.Fatalf("attachments %+v", b.Attachments)
	}
	want := []model.Diagnostic{
		{Source: source, Key: "a:1", Code: model.DiagnosticBadAttachment, Message: "missing"},
		{Source: source, Key: "a:2", Code: model.DiagnosticUnsupportedAttachment, Message: `unsupported source "url"`},
	}
	if !reflect.DeepEqual(b.Diagnostics, want) {
		t.Errorf("diagnostics %+v", b.Diagnostics)
	}
}
