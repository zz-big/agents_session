package service

import "runtime"

type About struct {
	Name           string `json:"name"`
	Version        string `json:"version"`
	System         string `json:"system"`
	InstallCommand string `json:"installCommand"`
}

func (d *Desktop) About() About {
	return About{Name: d.command, Version: d.version, System: systemName(runtime.GOOS) + " " + runtime.GOARCH, InstallCommand: installCommand(d.repository, runtime.GOOS)}
}

func systemName(system string) string {
	switch system {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	default:
		return system
	}
}

func installCommand(repository, system string) string {
	scripts := repository + "/releases/latest/download/"
	if system == "windows" {
		return "irm " + scripts + "install.ps1 | iex"
	}
	return "curl -fsSL " + scripts + "install.sh | sh"
}

func (d *Desktop) OpenLatestRelease() error { return d.openRepository("/releases/latest") }
func (d *Desktop) OpenRepository() error    { return d.openRepository("") }
func (d *Desktop) OpenIssues() error        { return d.openRepository("/issues") }

func (d *Desktop) openRepository(page string) error {
	shell, err := d.withShell()
	if err != nil {
		return err
	}
	return shell.OpenURL(d.repository + page)
}
