package remote_test

import (
	"errors"
	"os"
	"slices"
	"testing"

	"asx/internal/remote"
)

func TestMachinesAreAddedOnceInOrderAndRemovedByName(t *testing.T) {
	dir := t.TempDir()
	if got, err := remote.LoadMachines(dir); err != nil || len(got) != 0 {
		t.Fatalf("no file: %v, %v", got, err)
	}
	for _, host := range []string{"asx-studio", "asx-imac", "asx-studio"} {
		if _, err := remote.AddMachine(dir, host); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := remote.LoadMachines(dir); !slices.Equal(got, []string{"asx-studio", "asx-imac"}) {
		t.Fatalf("after adding: %v", got)
	}
	if got, err := remote.RemoveMachine(dir, "asx-studio"); err != nil || !slices.Equal(got, []string{"asx-imac"}) {
		t.Fatalf("after removing: %v, %v", got, err)
	}
	if _, err := remote.RemoveMachine(dir, "asx-studio"); !errors.Is(err, remote.ErrUnknownMachine) {
		t.Fatalf("removing twice: %v", err)
	}
}

func TestMachineNamesAreCheckedWhenAddedAndWhenRead(t *testing.T) {
	dir := t.TempDir()
	if _, err := remote.AddMachine(dir, "bad name"); err == nil {
		t.Fatal("a name with a space was added")
	}
	if err := os.WriteFile(remote.MachinesFile(dir), []byte(`{"hosts":["-bad"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := remote.LoadMachines(dir); err == nil {
		t.Fatal("a bad name in the file was accepted")
	}
}
