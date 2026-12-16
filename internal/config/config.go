package config

import (
	"bufio"
	"errors"
	"fmt"
	"mfeeder/internal/appdata"
	"mfeeder/internal/filelock"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	defaultExclusions = "chrome,explorer,WindowsTerminal,ChatGPT,mmc,TrGUI,Codex,ClickUp,Spotify,ApplicationFrameHost,PickerHost"
)

type Conf struct {
	exclusions []string
}

///// Conf methods

func (c *Conf) Exclusions() []string {
	return c.exclusions
}

func (c *Conf) ExcludesExe(exe string) bool {
	for _, value := range c.exclusions {
		if strings.EqualFold(value, exe) || strings.EqualFold(value, exe+".exe") {
			return true
		}
	}
	return false
}

func (c *Conf) Reload() (bool, error) {
	cfg, err := LoadConfig(false)
	if err != nil {
		return false, err
	}
	if slices.Equal(c.exclusions, cfg.exclusions) {
		return false, nil
	}

	c.exclusions = cfg.exclusions
	return true, nil
}

/////

// LoadConfig loads the config file or creates a default one if requested.
func LoadConfig(createIfMissing bool) (*Conf, error) {
	filePath, err := appdata.ConfFile()
	if err != nil {
		return nil, err
	}

	cfg, err := loadConfig(filePath)
	if !createIfMissing || !errors.Is(err, os.ErrNotExist) {
		return cfg, err
	}

	lock, err := filelock.Lock(filePath + ".lock")
	if err != nil {
		return nil, err
	}
	defer lock.Close()

	// Another process may have created or updated the file while we waited.
	cfg, err = loadConfig(filePath)
	if !errors.Is(err, os.ErrNotExist) {
		return cfg, err
	}
	return createDefault(filePath)
}

func loadConfig(filePath string) (*Conf, error) {
	cFile, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer cFile.Close()

	scan := bufio.NewScanner(cFile)
	cfg := Conf{}

	for first := true; scan.Scan(); first = false {
		line := scan.Text()
		if first {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, "EXCLUSIONS=") {
			if cfg.exclusions == nil {
				cfg.exclusions = []string{}
			}
			for _, value := range strings.Split(strings.TrimPrefix(line, "EXCLUSIONS="), ",") {
				value = strings.TrimSpace(value)
				if value != "" && !slices.Contains(cfg.exclusions, value) {
					cfg.exclusions = append(cfg.exclusions, value)
				}
			}
		}
	}

	if err = scan.Err(); err != nil {
		return nil, err
	}

	if cfg.exclusions == nil {
		return nil, errors.New("missing EXCLUSIONS entry")
	}
	return &cfg, nil
}

func createDefault(filePath string) (*Conf, error) {
	err := os.WriteFile(filePath, []byte("EXCLUSIONS="+defaultExclusions+"\n"), 0644)
	if err != nil {
		return nil, err
	}

	return &Conf{
		exclusions: strings.Split(defaultExclusions, ","),
	}, nil
}

// RmExclusion removes an exclusion from the config file if it exists
// and overwrites the file with the new exclusions
func RmExclusion(exc string) error {
	exc = strings.TrimSpace(exc)

	if exc == "" {
		return errors.New("empty exclusion not allowed")
	}

	return updateConfig(func(cfg *Conf) error {
		index := slices.Index(cfg.exclusions, exc)
		if index == -1 {
			return errors.New("exclusion not found, you should try an existing one")
		}
		cfg.exclusions = slices.Delete(cfg.exclusions, index, index+1)
		return nil
	})
}

// AddExclusion adds an exclusion to the config file if it doesn't exist
// and overwrites the file with the new exclusions
func AddExclusion(exc string) error {
	exc = strings.TrimSpace(exc)

	if exc == "" {
		return errors.New("empty exclusion not allowed")
	}

	if strings.ContainsAny(exc, ",\r\n") {
		return errors.New("exclusions cannot contain commas or line breaks")
	}

	return updateConfig(func(cfg *Conf) error {
		if slices.Contains(cfg.exclusions, exc) {
			return errors.New("exclusion already exists")
		}
		cfg.exclusions = append(cfg.exclusions, exc)
		return nil
	})
}

func updateConfig(update func(*Conf) error) error {
	filePath, err := appdata.ConfFile()
	if err != nil {
		return err
	}

	// Lock a separate file because saving replaces the configuration file.
	lock, err := filelock.Lock(filePath + ".lock")
	if err != nil {
		return err
	}
	defer lock.Close()

	cfg, err := loadConfig(filePath)
	if err != nil {
		return fmt.Errorf("error loading config: %w", err)
	}
	if err := update(cfg); err != nil {
		return err
	}
	return overwriteConf(filePath, cfg)
}

func overwriteConf(filePath string, cfg *Conf) error {
	file, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}

	content := string(file)
	bom := ""
	if strings.HasPrefix(content, "\uFEFF") {
		bom = "\uFEFF"
		content = strings.TrimPrefix(content, bom)
	}
	lines := strings.Split(content, "\n")

	for i, line := range lines {
		line = strings.TrimSpace(line)

		if strings.HasPrefix(line, "EXCLUSIONS=") {
			ending := ""
			if strings.HasSuffix(lines[i], "\r") {
				ending = "\r"
			}
			lines[i] = "EXCLUSIONS=" + strings.Join(cfg.exclusions, ",") + ending
		}
	}

	// The watcher can reload while the CLI is writing.
	tmp, err := os.CreateTemp(filepath.Dir(filePath), ".mfeeder-conf-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(bom + strings.Join(lines, "\n"))
	if err != nil {
		tmp.Close()
		return err
	}
	err = tmp.Close()
	if err != nil {
		return err
	}
	err = os.Rename(tmp.Name(), filePath)
	if err != nil {
		return err
	}
	return nil
}

func GetExclusions() ([]string, error) {
	cfg, err := LoadConfig(false)
	if err != nil {
		return nil, err
	}

	return cfg.exclusions, nil
}
