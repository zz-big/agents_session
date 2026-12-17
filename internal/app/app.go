package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"asx/internal/capture"
	"asx/internal/config"
	"asx/internal/fswatch"
	"asx/internal/install"
	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
	"asx/internal/provider/all"
	"asx/internal/remote"
	"asx/internal/service"
	"asx/internal/snapshot"
	"asx/internal/store"
	"asx/internal/store/sqlite"
	"asx/skills"
)

type Core struct {
	Control *capture.Engine
	Desktop *service.Desktop

	store     store.Store
	snapshots *snapshot.Store
	lock      *os.File
	remote    RemoteHost
	scope     *projects.Manager
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	mu        sync.Mutex
	started   bool
	stopped   bool
	halt      func() error
	release   func() error
}

var ErrInUse = errors.New("app: data directory is in use by another asx process")

type RemoteHost interface {
	service.RemoteHost
	remote.Dialer
	Resume() error
	Close() error
}

type NewRemoteHost func(dir, name string, source remote.Source, access *remote.Access) RemoteHost

func New(cfg config.Config, newRemote NewRemoteHost, shell service.Shell) (*Core, error) {
	core, ps, err := openCore(cfg)
	if err != nil {
		return nil, err
	}
	exe, err := installedExecutable()
	if err != nil {
		return nil, errors.Join(err, core.Stop())
	}
	command, err := bundledCommand(exe)
	if err != nil {
		return nil, errors.Join(err, core.Stop())
	}
	access, err := remote.OpenAccess(remote.AccessFile(cfg.DataDir))
	if err != nil {
		return nil, errors.Join(err, core.Stop())
	}
	hostname, err := os.Hostname()
	if err != nil {
		return nil, errors.Join(err, core.Stop())
	}
	core.remote = newRemote(filepath.Join(cfg.DataDir, nodeDir), config.Name()+"-"+hostname, remote.Source{Reader: core.store, Projects: core.scope.Selected}, access)
	machines := service.NewMachines(cfg.DataDir, service.Local(core.store, core.scope.Selected), func(host string) (service.MachineReader, error) {
		return remote.DialVia(host, core.remote)
	})
	core.Desktop = service.NewDesktop(service.DesktopDeps{
		Scope:      core.scope,
		Control:    core.Control,
		Agents:     agentNames(ps),
		AgentRoots: func(ctx context.Context) ([]string, error) { return dataDirs(ctx, ps) },
		Health:     func(ctx context.Context) (map[model.Agent]service.AgentHealth, error) { return Health(ctx, core.store) },
		Installer:  install.New(config.Name(), cfg.Home, skills.For(config.Name()), command, skillRoots(ps)),
		Remote:     core.remote,
		Machines:   machines,
		Shell:      shell,
		Command:    config.Name(),
		Bundle:     bundleOf(exe),
		EraseData:  func() error { return core.eraseData(cfg) },
	})
	return core, nil
}

func openCore(cfg config.Config) (*Core, []provider.Provider, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, nil, err
	}
	lock, err := os.OpenFile(filepath.Join(cfg.DataDir, lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil, fmt.Errorf("%w: %s", ErrInUse, cfg.DataDir)
		}
		return nil, nil, err
	}
	st, err := sqlite.Open(cfg.DBPath, sqlite.ReadWrite)
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	snaps, ps, scope, err := openScope(cfg)
	if err != nil {
		return nil, nil, errors.Join(err, st.Close(), lock.Close())
	}
	eng := capture.New(captureOptions(cfg), ps, st, fswatch.New(), scope)
	core := &Core{Control: eng, store: st, snapshots: snaps, lock: lock, scope: scope}
	core.halt = sync.OnceValue(core.haltNow)
	core.release = sync.OnceValue(lock.Close)
	return core, ps, nil
}

func openScope(cfg config.Config) (*snapshot.Store, []provider.Provider, *projects.Manager, error) {
	snaps := snapshot.New(filepath.Join(cfg.DataDir, snapshotsDir))
	ps := all.Providers(all.Deps{Home: cfg.Home, Snapshots: snaps})
	scope, err := projects.New(cfg.DataDir, ps)
	if err != nil {
		return nil, nil, nil, errors.Join(err, snaps.Close())
	}
	return snaps, ps, scope, nil
}

func dataDirs(ctx context.Context, ps []provider.Provider) ([]string, error) {
	var roots []string
	for _, p := range ps {
		d, err := p.Detect(ctx)
		if err != nil {
			return nil, err
		}
		if d.DataDir != "" {
			roots = append(roots, d.DataDir)
		}
	}
	return roots, nil
}

func captureOptions(cfg config.Config) capture.Options {
	return capture.Options{
		ReconcileInterval: cfg.ReconcileInterval,
		Debounce:          cfg.Debounce,
		ActiveWindow:      cfg.ActiveWindow,
		MaxParallelParse:  cfg.MaxParallelParse,
		MaxBatchBytes:     cfg.MaxBatchBytes,
	}
}

func (c *Core) Start() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started || c.stopped {
		return
	}
	c.started = true
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		if err := c.Control.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "capture:", err)
		}
	}()
	if c.remote != nil {
		if err := c.remote.Resume(); err != nil {
			fmt.Fprintln(os.Stderr, "remote access:", err)
		}
	}
}

func (c *Core) Stop() error { return errors.Join(c.halt(), c.release()) }

func (c *Core) haltNow() error {
	c.mu.Lock()
	c.stopped = true
	if c.cancel != nil {
		c.cancel()
	}
	c.mu.Unlock()
	c.wg.Wait()
	var remoteErr error
	if c.remote != nil {
		remoteErr = c.remote.Close()
	}
	return errors.Join(remoteErr, c.snapshots.Close(), c.store.Close())
}

func OpenReadOnly(cfg config.Config) (store.ReadOnly, func() error, error) {
	if _, err := os.Stat(cfg.DBPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, fmt.Errorf("database not found at %[1]s; create it with %[2]s projects add <dir> && %[2]s capture, or by starting the %[2]s app: %[3]w", cfg.DBPath, config.Name(), err)
		}
		return nil, nil, err
	}
	st, err := sqlite.Open(cfg.DBPath, sqlite.ReadOnly)
	if err != nil {
		return nil, nil, err
	}
	return st, st.Close, nil
}

func OpenProjects(cfg config.Config) (*service.Projects, func() error, error) {
	snaps, _, scope, err := openScope(cfg)
	if err != nil {
		return nil, nil, err
	}
	return service.NewProjects(scope), snaps.Close, nil
}

func OpenCapture(cfg config.Config) (*service.Capture, func() error, error) {
	core, _, err := openCore(cfg)
	if err != nil {
		return nil, nil, err
	}
	return service.NewCapture(core.scope, core.Control, core.Start), core.Stop, nil
}

func agentNames(ps []provider.Provider) []service.Agent {
	out := make([]service.Agent, 0, len(ps))
	for _, p := range ps {
		info := p.Info()
		out = append(out, service.Agent{Agent: info.Agent, DisplayName: info.DisplayName})
	}
	return out
}

func installedExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("app: locate executable: %w", err)
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", fmt.Errorf("app: resolve executable: %w", err)
	}
	temporary, err := onReadOnlyVolume(exe)
	if err != nil || temporary {
		return "", err
	}
	return exe, nil
}

func bundleOf(exe string) string {
	if bundle := filepath.Dir(filepath.Dir(filepath.Dir(exe))); filepath.Ext(bundle) == ".app" {
		return bundle
	}
	return ""
}

func bundledCommand(exe string) (string, error) {
	if exe == "" {
		return "", nil
	}
	command := filepath.Join(filepath.Dir(exe), config.Name())
	info, err := os.Stat(command)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("app: inspect bundled command: %w", err)
	}
	return command, nil
}

func onReadOnlyVolume(path string) (bool, error) {
	const mountReadOnly = 1
	var volume syscall.Statfs_t
	if err := syscall.Statfs(path, &volume); err != nil {
		return false, fmt.Errorf("app: inspect volume: %w", err)
	}
	return volume.Flags&mountReadOnly != 0, nil
}

func skillRoots(ps []provider.Provider) map[model.Agent]string {
	out := make(map[model.Agent]string, len(ps))
	for _, p := range ps {
		info := p.Info()
		out[info.Agent] = info.SkillDir
	}
	return out
}
