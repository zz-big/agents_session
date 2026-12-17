package snapshot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const Attempts = 5

var ErrUnstable = errors.New("snapshot: sources changed while copying")

var ErrClosed = errors.New("snapshot: store closed")

type Store struct {
	root string

	mu        sync.Mutex
	dir       string
	owned     *os.File
	sets      map[string]*snap
	closed    bool
	cleanup   []error
	afterCopy func()
}

type stamp struct {
	exists bool
	size   int64
	mod    time.Time
}

type snap struct {
	dir    string
	files  []string
	stamps []stamp
	refs   int
	stale  bool
}

func New(root string) *Store { return &Store{root: root, sets: map[string]*snap{}} }

func (s *Store) Acquire(ctx context.Context, sources []string) ([]string, func(), error) {
	if len(sources) == 0 {
		return nil, nil, errors.New("snapshot: no sources")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, nil, ErrClosed
	}
	key := strings.Join(sources, "\x00")
	stamps, err := stampsOf(sources)
	if err != nil {
		return nil, nil, err
	}
	if cur := s.sets[key]; cur != nil && slices.Equal(cur.stamps, stamps) {
		return s.lease(cur)
	}
	next, err := s.take(ctx, sources, stamps)
	if err != nil {
		return nil, nil, err
	}
	if old := s.sets[key]; old != nil {
		old.stale = true
		if old.refs == 0 {
			s.remove(old.dir)
		}
	}
	s.sets[key] = next
	return s.lease(next)
}

func (s *Store) lease(c *snap) ([]string, func(), error) {
	c.refs++
	var once sync.Once
	return slices.Clone(c.files), func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			c.refs--
			if c.stale && c.refs == 0 {
				s.remove(c.dir)
			}
		})
	}, nil
}

func (s *Store) take(ctx context.Context, sources []string, stamps []stamp) (*snap, error) {
	if !stamps[0].exists {
		return nil, fmt.Errorf("snapshot: %s: %w", sources[0], fs.ErrNotExist)
	}
	if s.dir == "" {
		if err := s.claim(); err != nil {
			return nil, err
		}
	}
	for range Attempts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c, err := s.copyOnce(sources, stamps)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		after, serr := stampsOf(sources)
		if serr != nil {
			if c != nil {
				s.remove(c.dir)
			}
			return nil, serr
		}
		if c != nil && slices.Equal(after, stamps) {
			return c, nil
		}
		if c != nil {
			s.remove(c.dir)
		}
		if !after[0].exists {
			return nil, fmt.Errorf("snapshot: %s: %w", sources[0], fs.ErrNotExist)
		}
		stamps = after
	}
	return nil, fmt.Errorf("%w: %s", ErrUnstable, sources[0])
}

const ownedPrefix = "owned-"

func (s *Store) claim() (err error) {
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return err
	}
	root, err := lock(s.root, syscall.LOCK_EX)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err := removeAbandoned(s.root); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(s.root, ownedPrefix)
	if err != nil {
		return err
	}
	owned, err := lock(dir, syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		return errors.Join(err, os.RemoveAll(dir))
	}
	s.dir, s.owned = dir, owned
	return nil
}

func removeAbandoned(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), ownedPrefix) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		free, err := lock(dir, syscall.LOCK_EX|syscall.LOCK_NB)
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := errors.Join(os.RemoveAll(dir), free.Close()); err != nil {
			return err
		}
	}
	return nil
}

func Erase(root string) error {
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), ownedPrefix) {
			errs = append(errs, os.RemoveAll(filepath.Join(root, e.Name())))
		}
	}
	return errors.Join(errs...)
}

func lock(dir string, how int) (*os.File, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		return nil, errors.Join(fmt.Errorf("snapshot: lock %s: %w", dir, err), f.Close())
	}
	return f, nil
}

func (s *Store) copyOnce(sources []string, stamps []stamp) (*snap, error) {
	dir, err := os.MkdirTemp(s.dir, "copy-")
	if err != nil {
		return nil, err
	}
	c := &snap{dir: dir, files: make([]string, len(sources)), stamps: stamps}
	for i, src := range sources {
		if !stamps[i].exists {
			continue
		}
		dst := filepath.Join(dir, filepath.Base(src))
		if err := copyFile(src, dst); err != nil {
			s.remove(dir)
			return nil, err
		}
		c.files[i] = dst
	}
	if s.afterCopy != nil {
		s.afterCopy()
	}
	return c, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func stampsOf(sources []string) ([]stamp, error) {
	out := make([]stamp, len(sources))
	for i, src := range sources {
		info, err := os.Stat(src)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i] = stamp{exists: true, size: info.Size(), mod: info.ModTime()}
	}
	return out, nil
}

func (s *Store) remove(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		s.cleanup = append(s.cleanup, err)
	}
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.sets = nil
	errs := s.cleanup
	if s.dir != "" {
		errs = append(errs, os.RemoveAll(s.dir), s.owned.Close())
	}
	return errors.Join(errs...)
}
