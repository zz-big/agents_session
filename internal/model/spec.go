package model

import (
	"errors"
	"fmt"
	"slices"
)

var ErrSpec = errors.New("model: batch violates the capture spec")

func specError(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrSpec}, args...)...)
}

func (k SessionKey) Check() error {
	if k.Agent == "" || k.NativeID == "" {
		return specError("session key %v lacks agent or native ID", k)
	}
	return nil
}

func (s Session) Check() error { return s.Key.Check() }

var TurnEnds = []TurnEnd{TurnOpen, TurnCompleted, TurnInterrupted, TurnError, TurnUnknown}

func (t Turn) Check() error {
	if err := t.Session.Check(); err != nil {
		return err
	}
	if t.Seq < 0 || !slices.Contains(TurnEnds, t.End) {
		return specError("turn %v/%d has seq %d and end state %q", t.Session, t.Seq, t.Seq, t.End)
	}
	return nil
}

func (i Item) Check() error {
	if err := i.Session.Check(); err != nil {
		return err
	}
	at := fmt.Sprintf("item %v/%d/%d", i.Session, i.TurnSeq, i.Seq)
	switch {
	case i.TurnSeq < 0 || i.Seq < 0 || i.Bytes < 0:
		return specError("%s has a negative position or size", at)
	case !slices.Contains(ItemKinds, i.Kind):
		return specError("%s has unknown kind %q", at, i.Kind)
	case i.Kind == ItemUserMessage && i.Text == nil:
		return specError("%s is a user message without text", at)
	case (i.Kind == ItemToolCall) != (i.Call != nil):
		return specError("%s of kind %q must carry a call exactly when it is a tool call", at, i.Kind)
	case i.Result != nil && i.Kind != ItemToolResult:
		return specError("%s of kind %q carries a tool result", at, i.Kind)
	}
	if c := i.Call; c != nil {
		if c.Name == "" {
			return specError("%s is a tool call without a name", at)
		}
		if c.ResultSeq != nil || c.OK != nil || c.Duration != nil {
			return specError("%s sets the call outcome, which is derived from its result", at)
		}
	}
	if r := i.Result; r != nil && (r.CallSeq < 0 || r.CallSeq == i.Seq) {
		return specError("%s links to call %d", at, r.CallSeq)
	}
	return nil
}

func (u Usage) Check() error {
	if err := u.Session.Check(); err != nil {
		return err
	}
	if u.Key == "" || u.TurnSeq < 0 {
		return specError("usage %v/%q has no key or a negative turn", u.Session, u.Key)
	}
	return nil
}

var AttachmentKinds = []AttachmentKind{AttachmentImage, AttachmentDocument, AttachmentFile}

func (a Attachment) Check() error {
	if err := a.Session.Check(); err != nil {
		return err
	}
	if a.MediaType == "" || a.Bytes < 0 || a.Index < 0 || !slices.Contains(AttachmentKinds, a.Kind) {
		return specError("attachment %v/%d/%d/%d lacks a media type, size or known kind", a.Session, a.TurnSeq, a.ItemSeq, a.Index)
	}
	return nil
}

func (t SessionTitle) Check() error { return t.Session.Check() }

func (d Diagnostic) Check() error {
	if d.Key == "" || d.Message == "" || !slices.Contains(DiagnosticCodes, d.Code) {
		return specError("diagnostic %q lacks a key, message or known code", d.Key)
	}
	return nil
}

func (b Batch) Check() error {
	var errs []error
	errs = appendChecks(errs, b.Sessions)
	errs = appendChecks(errs, b.Turns)
	errs = appendChecks(errs, b.Items)
	errs = appendChecks(errs, b.Usage)
	errs = appendChecks(errs, b.Titles)
	errs = appendChecks(errs, b.Attachments)
	errs = appendChecks(errs, b.Diagnostics)
	return errors.Join(errs...)
}

func appendChecks[T interface{ Check() error }](errs []error, rows []T) []error {
	for _, r := range rows {
		if err := r.Check(); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}
