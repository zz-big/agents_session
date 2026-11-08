package config

import (
	"errors"
	"path/filepath"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
func home() (string, error)                       { return "/Users/me", nil }

func TestLoadDefaultsToUserHome(t *testing.T) {
	c, err := Load(env(nil), home)
	if err != nil {
		t.Fatal(err)
	}
	if c.Home != "/Users/me" || c.DataDir != "/Users/me/Library/Application Support/asx" || c.DBPath != c.DataDir+"/asx.db" {
		t.Fatalf("%+v", c)
	}
}

func TestLoadRelocatesBothPaths(t *testing.T) {
	c, err := Load(env(map[string]string{EnvAgentHome: "/tmp/fake-home", EnvDataDir: "rel/data"}), func() (string, error) {
		return "", errors.New("must not be needed")
	})
	if err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs("rel/data")
	if c.Home != "/tmp/fake-home" || c.DataDir != abs || c.DBPath != filepath.Join(abs, "asx.db") {
		t.Fatalf("%+v", c)
	}
}

func TestLoadRelocatesOnePath(t *testing.T) {
	c, err := Load(env(map[string]string{EnvDataDir: "/tmp/data"}), home)
	if err != nil {
		t.Fatal(err)
	}
	if c.Home != "/Users/me" || c.DataDir != "/tmp/data" {
		t.Fatalf("%+v", c)
	}
}
