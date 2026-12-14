package install

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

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

const skillName = "asx"

type Installer struct {
	home  string
	skill []byte
	cli   string
	roots map[model.Agent]string
}

func New(home string, skill []byte, cli string, roots map[model.Agent]string) *Installer {
	own := make(map[model.Agent]string, len(roots))
	for agent, root := range roots {
		if root != "" {
			own[agent] = root
		}
	}
	return &Installer{home: home, skill: append([]byte(nil), skill...), cli: cli, roots: own}
}

func (i *Installer) CLIPath() string { return filepath.Join(i.home, ".local", "bin", skillName) }

func (i *Installer) SkillPath(agent model.Agent) (string, bool) {
	root, ok := i.roots[agent]
	if !ok {
		return "", false
	}
	return filepath.Join(i.home, root, skillName), true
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
	if !bytes.HasPrefix(data, []byte("---\nname: "+skillName+"\n")) {
		return Foreign, nil
	}
	return Outdated, nil
}

func (i *Installer) InstallSkill(agent model.Agent) error {
	path, ok := i.SkillPath(agent)
	if !ok {
		return fmt.Errorf("install: skill for %s: %w", agent, errors.ErrUnsupported)
	}
	state, err := i.SkillState(agent)
	if err != nil {
		return err
	}
	if state == Foreign {
		return fmt.Errorf("%w: %s", ErrForeign, path)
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
	path, ok := i.SkillPath(agent)
	if !ok {
		return fmt.Errorf("install: skill for %s: %w", agent, errors.ErrUnsupported)
	}
	state, err := i.SkillState(agent)
	if err != nil {
		return err
	}
	if state == Foreign {
		return fmt.Errorf("%w: %s", ErrForeign, path)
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
	if target != i.cli {
		return Foreign, nil
	}
	return Installed, nil
}

func (i *Installer) InstallCLI() error {
	state, err := i.CLIState()
	if err != nil {
		return err
	}
	switch state {
	case Unsupported:
		return fmt.Errorf("install: no asx command ships with this app: %w", errors.ErrUnsupported)
	case Installed, Foreign:
		return nil
	}
	if _, err := os.Stat(i.cli); err != nil {
		return fmt.Errorf("install: bundled command: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(i.CLIPath()), 0o755); err != nil {
		return fmt.Errorf("install: create command folder: %w", err)
	}
	if err := os.Symlink(i.cli, i.CLIPath()); err != nil {
		return fmt.Errorf("install: link command: %w", err)
	}
	return nil
}

func writeFile(path string, data []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".SKILL-*.tmp")
	if err != nil {
		return fmt.Errorf("install: create skill file: %w", err)
	}
	name := f.Name()
	defer func() {
		_ = f.Close()
		if err != nil {
			if removeErr := os.Remove(name); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				err = fmt.Errorf("%w; temporary skill cleanup: %v", err, removeErr)
			}
		}
	}()
	if _, err = f.Write(data); err != nil {
		return fmt.Errorf("install: write skill file: %w", err)
	}
	if err = f.Chmod(0o644); err != nil {
		return fmt.Errorf("install: set skill file mode: %w", err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("install: close skill file: %w", err)
	}
	if err = os.Rename(name, path); err != nil {
		return fmt.Errorf("install: replace skill file: %w", err)
	}
	return nil
}
