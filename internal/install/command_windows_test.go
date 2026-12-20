package install

import (
	"os"
	"testing"
)

func TestCommandCopyReplacesAnOlderBuildOfThisModuleButLeavesOtherPrograms(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	build, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	i, _ := setup(t)
	if err := os.WriteFile(i.cli, build, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, i.CLIPath(), string(build)+"older")
	if s, err := i.CLIState(); err != nil || s != Outdated {
		t.Fatalf("older build: %s, %v", s, err)
	}
	if err := i.InstallCLI(); err != nil {
		t.Fatal(err)
	}
	if s, err := i.CLIState(); err != nil || s != Installed {
		t.Fatalf("after update: %s, %v", s, err)
	}
	write(t, i.CLIPath(), "MZ another program")
	if s, err := i.CLIState(); err != nil || s != Foreign {
		t.Fatalf("other program: %s, %v", s, err)
	}
	if err := i.InstallCLI(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(i.CLIPath()); string(data) != "MZ another program" {
		t.Fatal("other program replaced")
	}
}
