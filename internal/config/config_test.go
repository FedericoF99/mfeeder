package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestDefaultConf(t *testing.T) {
	withConfigPath(t, filepath.Join(t.TempDir(), "mfeeder.conf"))

	cfg, err := LoadConfig(true)
	if err != nil {
		t.Errorf("error loading config: %v", err)
	}

	for _, exc := range strings.Split(defaultExclusions, ",") {
		if !slices.Contains(cfg.exclusions, exc) {
			t.Errorf("exclusion %s not found in config", exc)
		}
	}
}

func TestFileConf(t *testing.T) {
	createTempConf(t, "foo,bar")
	cfg, err := LoadConfig(true)
	if err != nil {
		t.Errorf("error loading config: %v", err)
	}

	if !slices.Contains(cfg.exclusions, "foo") || !slices.Contains(cfg.exclusions, "bar") {
		t.Errorf("exclusions not found in config: %v", cfg.exclusions)
	}
}

func TestEmptyFileConf(t *testing.T) {
	createTempConf(t, "")
	cfg, err := LoadConfig(true)
	if err != nil {
		t.Errorf("error loading config: %v", err)
	}

	if len(cfg.exclusions) != 0 {
		t.Errorf("exclusions should be empty in this test: %v", cfg.exclusions)
	}
}

func TestRmExclusion(t *testing.T) {
	createTempConf(t, "foo,bar")
	err := RmExclusion("foo")
	if err != nil {
		t.Errorf("error removing exclusion: %v", err)
	}
	cfg, err := LoadConfig(true)
	if err != nil {
		t.Errorf("error loading config: %v", err)
	}
	if slices.Contains(cfg.exclusions, "foo") {
		t.Errorf("remove exclusion failed")
	}
}

func TestAddExclusion(t *testing.T) {
	createTempConf(t, "foo,bar")
	err := AddExclusion("go")
	if err != nil {
		t.Errorf("error adding exclusion: %v", err)
	}
	cfg, err := LoadConfig(true)
	if err != nil {
		t.Errorf("error loading config: %v", err)
	}
	if !slices.Contains(cfg.exclusions, "go") {
		t.Errorf("add exclusion failed")
	}
}

func TestConcurrentExclusionUpdates(t *testing.T) {
	createTempConf(t, "keep,remove")

	const additions = 16
	start := make(chan struct{})
	var updates sync.WaitGroup
	for i := range additions {
		updates.Go(func() {
			<-start
			if err := AddExclusion(fmt.Sprintf("app-%d", i)); err != nil {
				t.Errorf("add exclusion: %v", err)
			}
		})
	}
	updates.Go(func() {
		<-start
		if err := RmExclusion("remove"); err != nil {
			t.Errorf("remove exclusion: %v", err)
		}
	})
	close(start)
	updates.Wait()

	exclusions, err := GetExclusions()
	if err != nil {
		t.Fatal(err)
	}
	if len(exclusions) != additions+1 || !slices.Contains(exclusions, "keep") || slices.Contains(exclusions, "remove") {
		t.Fatalf("concurrent changes were lost: %v", exclusions)
	}
}

func createTempConf(t *testing.T, exclusions string) {
	withConfigContent(t, "EXCLUSIONS="+exclusions+"\n")
}

func TestLoadConfigWithoutOverwriteReturnsMissingFileError(t *testing.T) {
	withConfigPath(t, filepath.Join(t.TempDir(), "missing.conf"))

	if _, err := LoadConfig(false); err == nil {
		t.Fatal("expected missing config error")
	}
}

func TestAddExclusionDuplicateFails(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=foo,bar\n")

	if err := AddExclusion("foo"); err == nil {
		t.Fatal("expected duplicate exclusion error")
	}
}

func TestAddExclusionRejectsEmptyValue(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=foo,bar\n")

	if err := AddExclusion(""); err == nil {
		t.Fatal("expected empty exclusion error")
	}
}

func TestAddExclusionTrimsAndDetectsDuplicate(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=foo,bar\n")

	if err := AddExclusion(" foo "); err == nil {
		t.Fatal("expected spaced duplicate exclusion error")
	}
}

func TestRemoveMissingExclusionFails(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=foo,bar\n")

	if err := RmExclusion("missing"); err == nil {
		t.Fatal("expected missing exclusion error")
	}
}

func TestRemoveExclusionTrimsInput(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=foo,bar\n")

	if err := RmExclusion(" foo "); err != nil {
		t.Fatalf("remove exclusion should trim input: %v", err)
	}
	cfg, err := LoadConfig(false)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if slices.Contains(cfg.Exclusions(), "foo") {
		t.Fatalf("trimmed exclusion was not removed: %#v", cfg.Exclusions())
	}
}

func TestAddAndRemoveExclusionFailWhenConfigHasNoExclusions(t *testing.T) {
	withConfigContent(t, "OTHER=value\n")

	if err := AddExclusion("foo"); err == nil {
		t.Fatal("expected add exclusion to fail without EXCLUSIONS entry")
	}
	if err := RmExclusion("foo"); err == nil {
		t.Fatal("expected remove exclusion to fail without EXCLUSIONS entry")
	}
}

func TestGetExclusions(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=foo,bar\n")

	exclusions, err := GetExclusions()
	if err != nil {
		t.Fatalf("get exclusions: %v", err)
	}
	if !reflect.DeepEqual(exclusions, []string{"foo", "bar"}) {
		t.Fatalf("unexpected exclusions: %#v", exclusions)
	}
}

func TestLoadConfigIgnoresEmptyAndUnknownLines(t *testing.T) {
	withConfigContent(t, "\nUNKNOWN=value\n  EXCLUSIONS=foo,bar  \n")

	cfg, err := LoadConfig(false)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if !reflect.DeepEqual(cfg.Exclusions(), []string{"foo", "bar"}) {
		t.Fatalf("unexpected exclusions: %#v", cfg.Exclusions())
	}
}

func TestLoadConfigTrimsExclusionValues(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=foo, bar, baz\n")

	cfg, err := LoadConfig(false)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if !reflect.DeepEqual(cfg.Exclusions(), []string{"foo", "bar", "baz"}) {
		t.Fatalf("unexpected exclusions: %#v", cfg.Exclusions())
	}
}

func TestLoadConfigRejectsEmptyExclusionTokens(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=foo,,bar\n")

	if cfg, err := LoadConfig(false); err != nil {
		t.Fatal("expected error on empty exclusion token")
	} else {
		if len(cfg.Exclusions()) != 2 {
			t.Fatalf("expected 2 exclusions, got %d", len(cfg.Exclusions()))
		}
	}
}

func TestLoadConfigRejectsDuplicateExclusionTokens(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=foo,bar,foo\n")

	if cfg, err := LoadConfig(false); err != nil {
		t.Fatal("unexpected error on duplicate exclusion token")
	} else if cfg == nil {
		t.Fatalf("expected config to be non-nil")
	} else {
		if len(cfg.Exclusions()) != 2 {
			t.Fatalf("expected 2 exclusions, got %d", len(cfg.Exclusions()))
		}
	}
}

func withConfigContent(t *testing.T, content string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "mfeeder.conf")
	withConfigPath(t, path)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func withConfigPath(t *testing.T, path string) {
	t.Helper()
	t.Setenv("MFEEDER_DATA_DIR", filepath.Dir(path))
}

func TestReloadPreservesTitlesAndMatchesExecutableCase(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=Quarterly Review, Code.EXE\n")
	cfg, err := LoadConfig(false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cfg.Exclusions(), "Quarterly Review") || !cfg.ExcludesExe("code") {
		t.Fatal(cfg.Exclusions())
	}
	if err := RmExclusion("Code.EXE"); err != nil {
		t.Fatal(err)
	}
	if err := RmExclusion("Quarterly Review"); err != nil {
		t.Fatal(err)
	}
	if err := AddExclusion("New Title"); err != nil {
		t.Fatal(err)
	}
	changed, err := cfg.Reload()
	if err != nil || !changed || !slices.Contains(cfg.Exclusions(), "New Title") || cfg.ExcludesExe("CODE") {
		t.Fatalf("reload: %v, %v", cfg.Exclusions(), err)
	}
}

func TestWindowsConfigRoundTrip(t *testing.T) {
	withConfigContent(t, "\uFEFFEXCLUSIONS=One\r\nOTHER=value\r\n")
	cfg, err := LoadConfig(true)
	if err != nil || !cfg.ExcludesExe("One") {
		t.Fatalf("read exclusions with BOM: %v, %v", cfg, err)
	}
	if err := AddExclusion("Two"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("MFEEDER_DATA_DIR"), "mfeeder.conf"))
	if err != nil || string(data) != "\uFEFFEXCLUSIONS=One,Two\r\nOTHER=value\r\n" {
		t.Fatalf("updated config: %q, %v", data, err)
	}
	for _, value := range []string{"one,two", "one\ntwo", "one\rtwo"} {
		if err := AddExclusion(value); err == nil {
			t.Fatalf("accepted invalid exclusion %q", value)
		}
	}
}

func TestMissingExclusionsOnStartupAndReload(t *testing.T) {
	withConfigContent(t, "EXCLUSIONS=One\n")
	cfg, err := LoadConfig(true)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(os.Getenv("MFEEDER_DATA_DIR"), "mfeeder.conf")
	if err := os.WriteFile(path, []byte("OTHER=value\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(true); err == nil {
		t.Fatal("expected startup error with missing exclusions")
	}
	if changed, err := cfg.Reload(); changed || err == nil || !cfg.ExcludesExe("One") {
		t.Fatalf("lost active exclusions: %v, %v", cfg, err)
	}
}
