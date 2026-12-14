package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type windowSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

var (
	defaultWindowSize = windowSize{Width: 1280, Height: 820}
	minWindowSize     = windowSize{Width: 720, Height: 480}
)

const windowFile = "window.json"

func readWindowSize(path string) (windowSize, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return defaultWindowSize, nil
	}
	if err != nil {
		return defaultWindowSize, fmt.Errorf("window: read size: %w", err)
	}
	var size windowSize
	if err := json.Unmarshal(data, &size); err != nil {
		return defaultWindowSize, fmt.Errorf("window: decode size: %w", err)
	}
	if size.Width < minWindowSize.Width || size.Height < minWindowSize.Height {
		return defaultWindowSize, fmt.Errorf("window: size %dx%d is below the minimum %dx%d", size.Width, size.Height, minWindowSize.Width, minWindowSize.Height)
	}
	return size, nil
}

func writeWindowSize(path string, size windowSize) (err error) {
	data, err := json.Marshal(size)
	if err != nil {
		return fmt.Errorf("window: encode size: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("window: create data dir: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".window-*.tmp")
	if err != nil {
		return fmt.Errorf("window: create size: %w", err)
	}
	name := f.Name()
	defer func() {
		_ = f.Close()
		if err != nil {
			if removeErr := os.Remove(name); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				err = fmt.Errorf("%w; temporary size cleanup: %v", err, removeErr)
			}
		}
	}()
	if _, err = f.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("window: write size: %w", err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("window: close size: %w", err)
	}
	if err = os.Rename(name, path); err != nil {
		return fmt.Errorf("window: replace size: %w", err)
	}
	return nil
}

type windowSizeSaver struct {
	path     string
	schedule func(func()) (cancel func())
	save     func(string, windowSize) error
	fail     func(error)

	mu     sync.Mutex
	cancel func()
	last   windowSize
}

func afterQuiet(delay time.Duration) func(func()) func() {
	return func(f func()) func() {
		t := time.AfterFunc(delay, f)
		return func() { t.Stop() }
	}
}

func (s *windowSizeSaver) resized(size windowSize) {
	if size.Width < minWindowSize.Width || size.Height < minWindowSize.Height {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = size
	if s.cancel != nil {
		s.cancel()
	}
	s.cancel = s.schedule(s.flush)
}

func (s *windowSizeSaver) discard() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

func (s *windowSizeSaver) flush() {
	s.mu.Lock()
	size := s.last
	s.mu.Unlock()
	if err := s.save(s.path, size); err != nil {
		s.fail(err)
	}
}
