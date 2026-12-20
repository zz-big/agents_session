package install

import (
	"bytes"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"

	"asx/internal/atomicfile"
)

func (i *Installer) CLIPath() string { return filepath.Join(i.home, ".local", "bin", i.name+".exe") }

func (i *Installer) CLIState() (State, error) {
	if i.cli == "" {
		return Unsupported, nil
	}
	info, err := os.Lstat(i.CLIPath())
	if errors.Is(err, fs.ErrNotExist) {
		return Absent, nil
	}
	if err != nil {
		return "", fmt.Errorf("install: inspect command: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Foreign, nil
	}
	same, err := sameContents(i.CLIPath(), i.cli)
	if err != nil {
		return "", fmt.Errorf("install: compare command: %w", err)
	}
	if same {
		return Installed, nil
	}
	if !builtFromThisModule(i.CLIPath()) {
		return Foreign, nil
	}
	return Outdated, nil
}

func builtFromThisModule(path string) bool {
	own, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	other, err := buildinfo.ReadFile(path)
	return err == nil && other.Main.Path == own.Main.Path
}

func sameContents(a, b string) (bool, error) {
	fa, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer fb.Close()
	ia, err := fa.Stat()
	if err != nil {
		return false, err
	}
	ib, err := fb.Stat()
	if err != nil {
		return false, err
	}
	if ia.Size() != ib.Size() {
		return false, nil
	}
	bufA, bufB := make([]byte, 1<<20), make([]byte, 1<<20)
	for {
		na, errA := io.ReadFull(fa, bufA)
		nb, errB := io.ReadFull(fb, bufB)
		if !bytes.Equal(bufA[:na], bufB[:nb]) {
			return false, nil
		}
		doneA := errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF)
		doneB := errors.Is(errB, io.EOF) || errors.Is(errB, io.ErrUnexpectedEOF)
		if errA != nil && !doneA {
			return false, errA
		}
		if errB != nil && !doneB {
			return false, errB
		}
		if doneA || doneB {
			return doneA && doneB, nil
		}
	}
}

const noCommandHint = ""

func (i *Installer) placeCommand() error {
	data, err := os.ReadFile(i.cli)
	if err != nil {
		return fmt.Errorf("install: read bundled command: %w", err)
	}
	if err := atomicfile.Write(i.CLIPath(), data, 0o755); err != nil {
		return fmt.Errorf("install: copy command: %w", err)
	}
	return nil
}
