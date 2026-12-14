package remote_test

import (
	"os"

	"testing"

	"asx/internal/remote"
)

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
