package config

import (
	"io/fs"
	"testing"
)

func reader(files map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		s, ok := files[p]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return []byte(s), nil
	}
}

func TestConfigDefaults(t *testing.T) {
	c, err := Load(reader(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Caps != (Caps{6, 3, 4, 3}) {
		t.Errorf("caps %+v", c.Caps)
	}
	if c.History != (HistoryConfig{10000, 24, 5, 50, 30}) {
		t.Errorf("history %+v", c.History)
	}
	if len(c.IncidentPrefixes) != 4 || c.IncidentPrefixes[3] != "CVE" {
		t.Errorf("prefixes %v", c.IncidentPrefixes)
	}
	if !c.CheckEnabled("dead_path") {
		t.Error("checks default on")
	}
}

func TestConfigOverrides(t *testing.T) {
	c, err := Load(reader(map[string]string{Path: "adr_dirs: [docs/rfcs/]\nchecks: {dead_path: false}\ncaps: {conventions: 9}\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.ADRDirs[0] != "docs/rfcs/" || c.CheckEnabled("dead_path") || c.Caps.Conventions != 9 || c.Caps.Decisions != 3 {
		t.Errorf("%+v", c)
	}
}

func TestConfigEmptyFile(t *testing.T) {
	if _, err := Load(reader(map[string]string{Path: ""})); err != nil {
		t.Fatal(err)
	}
}

func TestConfigUnknownKey(t *testing.T) {
	if _, err := Load(reader(map[string]string{Path: "adr_dir: [x]\n"})); err == nil {
		t.Fatal("unknown key accepted")
	}
}

func TestConfigRejectsOutsideDir(t *testing.T) {
	for _, d := range []string{"../x", "/etc", "a/../../b"} {
		if _, err := Load(reader(map[string]string{Path: "postmortem_dirs: [" + d + "]\n"})); err == nil {
			t.Errorf("%s accepted", d)
		}
	}
}
