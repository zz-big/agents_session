package linefile

import (
	"testing"

	"asx/internal/model"
)

func TestCatalogWildcardCoversOnlyDirectChildren(t *testing.T) {
	c := Catalog{Roles: map[string]Role{"a": Handled, "e/x": Handled, "e/*": Ignored, "e/item/U": Handled}}
	for kind, want := range map[string]Role{"a": Handled, "e/x": Handled, "e/y": Ignored, "e/item/U": Handled} {
		if got, ok := c.Role(kind); !ok || got != want {
			t.Errorf("%s: role %v %v, want %v", kind, got, ok, want)
		}
	}
	for _, kind := range []string{"b", "a/x", "", "e/item/V"} {
		if _, ok := c.Role(kind); ok {
			t.Errorf("%s: want unregistered", kind)
		}
	}
}

func TestCatalogReportsEachUnregisteredKindUnderOneKey(t *testing.T) {
	c := Catalog{Roles: map[string]Role{"a": Handled}}
	var b model.Batch
	for _, kind := range []string{"a", "new", "new"} {
		c.Report(kind, &b)
	}
	if len(b.Diagnostics) != 2 || b.Diagnostics[0].Key != "kind:new" || b.Diagnostics[0].Code != model.DiagnosticUnknownRecord {
		t.Fatalf("diagnostics %+v", b.Diagnostics)
	}
}

func TestReportUnknownAddsOneDiagnosticPerKindInABatch(t *testing.T) {
	var b model.Batch
	for _, kind := range []string{"part/x", "part/x", "part/y"} {
		ReportUnknown(&b, kind)
	}
	if len(b.Diagnostics) != 2 || b.Diagnostics[0].Key != "kind:part/x" || b.Diagnostics[1].Key != "kind:part/y" || b.Diagnostics[0].Code != model.DiagnosticUnknownRecord {
		t.Fatalf("diagnostics %+v", b.Diagnostics)
	}
}
