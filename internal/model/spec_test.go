package model

import (
	"errors"
	"testing"
	"time"
)

func TestBatchCheckRejectsEachSpecViolation(t *testing.T) {
	key := SessionKey{Agent: "fake", NativeID: "s"}
	text, ok, d := "x", true, time.Second
	seq := 1
	cases := map[string]Batch{
		"session key":            {Sessions: []Session{{Key: SessionKey{Agent: "fake"}}}},
		"turn end":               {Turns: []Turn{{Session: key, End: "done"}}},
		"item kind":              {Items: []Item{{Session: key, Kind: "note", Text: &text}}},
		"user message text":      {Items: []Item{{Session: key, Kind: ItemUserMessage}}},
		"tool call without call": {Items: []Item{{Session: key, Kind: ItemToolCall}}},
		"call on another kind":   {Items: []Item{{Session: key, Kind: ItemAssistantMessage, Call: &Call{Name: "run"}}}},
		"call name":              {Items: []Item{{Session: key, Kind: ItemToolCall, Call: &Call{}}}},
		"call result seq":        {Items: []Item{{Session: key, Kind: ItemToolCall, Call: &Call{Name: "run", ResultSeq: &seq}}}},
		"call outcome":           {Items: []Item{{Session: key, Kind: ItemToolCall, Call: &Call{Name: "run", OK: &ok}}}},
		"call duration":          {Items: []Item{{Session: key, Kind: ItemToolCall, Call: &Call{Name: "run", Duration: &d}}}},
		"result on another kind": {Items: []Item{{Session: key, Kind: ItemAssistantMessage, Result: &Result{CallSeq: 0}}}},
		"result links to itself": {Items: []Item{{Session: key, Seq: 2, Kind: ItemToolResult, Result: &Result{CallSeq: 2}}}},
		"usage key":              {Usage: []Usage{{Session: key}}},
		"attachment media type":  {Attachments: []Attachment{{Session: key, Kind: AttachmentImage}}},
		"diagnostic code":        {Diagnostics: []Diagnostic{{Key: "k", Message: "m", Code: "other"}}},
	}
	for name, b := range cases {
		if err := b.Check(); !errors.Is(err, ErrSpec) {
			t.Errorf("%s: %v, want ErrSpec", name, err)
		}
	}
	valid := Batch{
		Sessions: []Session{{Key: key}},
		Turns:    []Turn{{Session: key, End: TurnOpen}},
		Items: []Item{
			{Session: key, Kind: ItemUserMessage, Text: &text},
			{Session: key, Seq: 1, Kind: ItemToolCall, Call: &Call{Name: "run"}},
			{Session: key, Seq: 2, Kind: ItemToolResult, Result: &Result{CallSeq: 1, OK: &ok, Duration: &d}},
		},
	}
	if err := valid.Check(); err != nil {
		t.Fatal(err)
	}
}
