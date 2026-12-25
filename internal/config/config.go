package config

import (
	"os"
	"path/filepath"
)

type Config struct {
	Addr         string
	DataDir      string
	DBPath       string
	MasterKeyDir string
	MasterPass   string
	DefaultRepo  string
}

func Default() Config {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	dataDir := os.Getenv("DEVGENT_BOX_DIR")
	if dataDir == "" {
		dataDir = os.Getenv("LORELINE_HUB_DIR")
	}
	if dataDir == "" {
		preferred := filepath.Join(home, ".devgent-box")
		legacy := filepath.Join(home, ".loreline-hub")
		if _, err := os.Stat(filepath.Join(preferred, "hub.db")); err == nil {
			dataDir = preferred
		} else if _, err := os.Stat(filepath.Join(legacy, "hub.db")); err == nil {
			// Seamless zero-loss compatibility for existing installations
			dataDir = legacy
		} else {
			dataDir = preferred
		}
	}
	masterPass := os.Getenv("DEVGENT_MASTER_KEY")
	if masterPass == "" {
		masterPass = os.Getenv("LORELINE_MASTER_KEY")
	}
	cwd, _ := os.Getwd()
	return Config{
		Addr:         "127.0.0.1:7420",
		DataDir:      dataDir,
		DBPath:       filepath.Join(dataDir, "hub.db"),
		MasterKeyDir: dataDir,
		MasterPass:   masterPass,
		DefaultRepo:  cwd,
	}
}

func (c *Config) EnsureDirs() error {
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return err
	}
	c.DBPath = filepath.Join(c.DataDir, "hub.db")
	c.MasterKeyDir = c.DataDir
	return nil
}

// Version is overridden by the release binary at startup.
var Version = "2.1.0-dev"
