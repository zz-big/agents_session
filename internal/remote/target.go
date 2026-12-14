package remote

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const targetFile = "remote-target.json"

const (
	requestTimeout = time.Minute
	connectTimeout = 10 * time.Second
)

type target struct {
	Host string `json:"host"`
}

func ValidHost(host string) error {
	if host == "" || len(host) > 253 || strings.HasPrefix(host, "-") || strings.HasPrefix(host, ".") {
		return fmt.Errorf("remote: %q is not a host name", host)
	}
	for _, r := range host {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return fmt.Errorf("remote: %q is not a host name", host)
		}
	}
	return nil
}

func LoadTarget(dataDir string) (string, error) {
	var t target
	if _, err := readJSON(filepath.Join(dataDir, targetFile), &t); err != nil {
		return "", err
	}
	if t.Host != "" {
		if err := ValidHost(t.Host); err != nil {
			return "", err
		}
	}
	return t.Host, nil
}

func SaveTarget(dataDir, host string) error {
	if err := ValidHost(host); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dataDir, targetFile), target{Host: host})
}

func ClearTarget(dataDir string) error {
	err := os.Remove(filepath.Join(dataDir, targetFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remote: clear default host: %w", err)
	}
	return nil
}

func Dial(host string) (*Client, error) {
	if err := ValidHost(host); err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: connectTimeout}).DialContext
	return NewClient("http://"+host, &http.Client{Timeout: requestTimeout, Transport: transport}), nil
}
