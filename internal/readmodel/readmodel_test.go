package readmodel_test

import (
	"testing"

	"asx/internal/readmodel"
)

func TestAttachmentLabelsNameTheLocalFileOfReferences(t *testing.T) {
	name, path := "plan.docx", "/Users/me/Downloads/plan.docx"
	ref := readmodel.Attachment{Kind: "document", Name: &name, MediaType: "application/msword", Path: &path}
	if got := ref.Label(); got != "[document: plan.docx, application/msword, local file /Users/me/Downloads/plan.docx]" {
		t.Errorf("reference label %q", got)
	}
	ref.Bytes = 2048
	if got := ref.Label(); got != "[document: plan.docx, application/msword, 2.0 KB, local file /Users/me/Downloads/plan.docx]" {
		t.Errorf("reference label with size %q", got)
	}
}
