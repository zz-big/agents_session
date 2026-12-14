package linefile

import (
	"testing"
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
