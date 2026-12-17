package install

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"asx/internal/atomicfile"
	"asx/internal/model"
)

type State string

const (
	Absent      State = "absent"
	Installed   State = "installed"
	Outdated    State = "outdated"
	Foreign     State = "foreign"
	Unsupported State = "unsupported"
)

var ErrForeign = errors.New("install: path is not managed by asx")

type Installer struct {
	name  string
	home  string
	skill []byte
	cli   string
	roots map[model.Agent]string
}

func New(name, home string, skill []byte, cli string, roots map[model.Agent]string) *Installer {
	own := make(map[model.Agent]string, len(roots))
	for agent, root := range roots {
		if root != "" {
			own[agent] = root
		}
	}
	return &Installer{name: name, home: home, skill: append([]byte(nil), skill...), cli: cli, roots: own}
}

func (i *Installer) CLIPath() string { return filepath.Join(i.home, ".local", "bin", i.name) }

func (i *Installer) SkillPath(agent model.Agent) (string, bool) {
	root, ok := i.roots[agent]
	if !ok {
		return "", false
	}
	return filepath.Join(i.home, root, i.name), true
}

func (i *Installer) SkillState(agent model.Agent) (State, error) {
	path, ok := i.SkillPath(agent)
	if !ok {
		return Unsupported, nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Absent, nil
	}
	if err != nil {
		return "", fmt.Errorf("install: inspect skill: %w", err)
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if err != nil {
			return "", fmt.Errorf("install: read skill link: %w", err)
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		target = filepath.Clean(target)
		if target == path || !i.managedPath(target) {
			return Foreign, nil
		}
		return i.skillFileState(filepath.Join(target, "SKILL.md"), true)
	case info.IsDir():
		entries, err := os.ReadDir(path)
		if err != nil {
			return "", fmt.Errorf("install: read skill: %w", err)
		}
		if len(entries) != 1 || entries[0].Name() != "SKILL.md" || !entries[0].Type().IsRegular() {
			return Foreign, nil
		}
		return i.skillFileState(filepath.Join(path, "SKILL.md"), false)
	default:
		return Foreign, nil
	}
}

func (i *Installer) managedPath(path string) bool {
	for agent := range i.roots {
		if own, _ := i.SkillPath(agent); own == path {
			return true
		}
	}
	return false
}

func (i *Installer) skillFileState(path string, linked bool) (State, error) {
	data, err := os.ReadFile(path)
	if linked && errors.Is(err, fs.ErrNotExist) {
		return Outdated, nil
	}
	if err != nil {
		return "", fmt.Errorf("install: read skill: %w", err)
	}
	if bytes.Equal(data, i.skill) {
		return Installed, nil
	}
	if !bytes.HasPrefix(data, []byte("---\nname: "+i.name+"\n")) {
		return Foreign, nil
	}
	return Outdated, nil
}

func (i *Installer) ownSkill(agent model.Agent) (path string, state State, err error) {
	path, ok := i.SkillPath(agent)
	if !ok {
		return "", "", fmt.Errorf("install: skill for %s: %w", agent, errors.ErrUnsupported)
	}
	state, err = i.SkillState(agent)
	if err != nil {
		return "", "", err
	}
	if state == Foreign {
		return "", "", fmt.Errorf("%w: %s", ErrForeign, path)
	}
	return path, state, nil
}

func (i *Installer) InstallSkill(agent model.Agent) error {
	path, state, err := i.ownSkill(agent)
	if err != nil {
		return err
	}
	if state == Installed {
		if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeSymlink == 0 {
			return nil
		}
	}
	if err := i.removeSkill(path); err != nil {
		return err
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return fmt.Errorf("install: create skill: %w", err)
	}
	return writeFile(filepath.Join(path, "SKILL.md"), i.skill)
}

func (i *Installer) RemoveSkill(agent model.Agent) error {
	path, _, err := i.ownSkill(agent)
	if err != nil {
		return err
	}
	return i.removeSkill(path)
}

func (i *Installer) removeSkill(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("install: inspect skill: %w", err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("install: remove skill link: %w", err)
		}
		return nil
	}
	if err := os.Remove(filepath.Join(path, "SKILL.md")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("install: remove skill: %w", err)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("install: remove skill folder: %w", err)
	}
	return nil
}

func (i *Installer) CLIState() (State, error) {
	if i.cli == "" {
		return Unsupported, nil
	}
	path := i.CLIPath()
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Absent, nil
	}
	if err != nil {
		return "", fmt.Errorf("install: inspect command: %w", err)
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return Foreign, nil
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", fmt.Errorf("install: read command link: %w", err)
	}
	if target == i.cli {
		return Installed, nil
	}
	if !i.bundledCommand(target) {
		return Foreign, nil
	}
	if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
		return Outdated, nil
	} else if err != nil {
		return "", fmt.Errorf("install: inspect linked command: %w", err)
	}
	return Foreign, nil
}

func (i *Installer) bundledCommand(path string) bool {
	folder := filepath.Dir(path)
	contents := filepath.Dir(folder)
	return filepath.IsAbs(path) && filepath.Base(path) == i.name && filepath.Base(folder) == "MacOS" &&
		filepath.Base(contents) == "Contents" && filepath.Ext(filepath.Dir(contents)) == ".app"
}

func (i *Installer) InstallCLI() error {
	state, err := i.CLIState()
	if err != nil {
		return err
	}
	switch state {
	case Unsupported:
		return fmt.Errorf("install: this copy of the app has no %s command to link; open asx from Applications: %w", i.name, errors.ErrUnsupported)
	case Installed, Foreign:
		return nil
	}
	if _, err := os.Stat(i.cli); err != nil {
		return fmt.Errorf("install: bundled command: %w", err)
	}
	if state == Outdated {
		if err := i.RemoveCLI(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(i.CLIPath()), 0o755); err != nil {
		return fmt.Errorf("install: create command folder: %w", err)
	}
	if err := os.Symlink(i.cli, i.CLIPath()); err != nil {
		return fmt.Errorf("install: link command: %w", err)
	}
	return nil
}

func (i *Installer) RemoveCLI() error {
	state, err := i.CLIState()
	if err != nil || state != Installed && state != Outdated {
		return err
	}
	if err := os.Remove(i.CLIPath()); err != nil {
		return fmt.Errorf("install: remove command link: %w", err)
	}
	return nil
}

func writeFile(path string, data []byte) error {
	if err := atomicfile.Write(path, data, 0o644); err != nil {
		return fmt.Errorf("install: write skill file: %w", err)
	}
	return nil
}
