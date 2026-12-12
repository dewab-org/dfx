package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dewab-org/dfx/internal/config"
)

func runCmd(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var out, errBuf bytes.Buffer
	cmd := NewRootCommand("test", &out, &errBuf)
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	err := cmd.Execute()
	return out.String(), errBuf.String(), err
}

func TestConfigPathReportsMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv(config.EnvConfigPath, path)

	out, _, err := runCmd(t, "config", "path")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, path) {
		t.Errorf("output %q does not name %q", out, path)
	}
	// Printing a bare path would imply a file is there.
	if !strings.Contains(out, "does not exist") {
		t.Errorf("output %q does not say the file is absent", out)
	}
}

func TestConfigPathReportsExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[defaults]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, path)

	out, _, err := runCmd(t, "config", "path")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "does not exist") {
		t.Errorf("existing file reported as absent: %q", out)
	}
	if strings.TrimSpace(out) != path {
		t.Errorf("output = %q, want just %q", out, path)
	}
}

func TestConfigShowPrintsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	const body = "[defaults]\ntheme = \"none\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, path)

	out, _, err := runCmd(t, "config", "show")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, body) {
		t.Errorf("output does not contain the file:\n%s", out)
	}
	if !strings.Contains(out, path) {
		t.Errorf("output does not name the file:\n%s", out)
	}
}

func TestConfigShowWithNoFile(t *testing.T) {
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "absent.toml"))
	out, _, err := runCmd(t, "config", "show")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "built-in defaults") {
		t.Errorf("output = %q", out)
	}
}

func TestConfigInitWritesAndRefusesToClobber(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	t.Setenv(config.EnvConfigPath, path)

	if _, _, err := runCmd(t, "config", "init"); err != nil {
		t.Fatalf("config init: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("init did not create the file: %v", err)
	}

	// A second run must not silently overwrite the user's edits.
	if _, _, err := runCmd(t, "config", "init"); err == nil {
		t.Error("config init overwrote an existing file without --force")
	}
	if _, _, err := runCmd(t, "config", "init", "--force"); err != nil {
		t.Errorf("config init --force: %v", err)
	}

	// The starter file must parse, and must not change behaviour just by
	// existing: every setting is commented out.
	res, err := config.Load()
	if err != nil {
		t.Fatalf("the starter config does not parse: %v", err)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("the starter config warns: %v", res.Warnings)
	}
	if res.Config.Defaults.Theme != nil || res.Config.Filters.All != nil ||
		res.Config.Defaults.Bar != nil || len(res.Config.Themes) != 0 {
		t.Error("the starter config sets something; every key should be commented out")
	}

	// Every key it documents should be a key dfx knows, so the file cannot
	// drift away from the parser.
	if strings.Contains(string(data), "bar_style") != true {
		t.Error("the starter config does not document bar_style")
	}
}

func TestConfigInitStarterFileHasNoUnknownKeysWhenUncommented(t *testing.T) {
	// Strip the leading "# " from setting lines and check the result still
	// parses with no unknown-key warnings. This is what catches a config key
	// being renamed in code but not in the starter file.
	var b strings.Builder
	for _, line := range strings.Split(starterConfig, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "# ") {
			b.WriteString(line + "\n")
			continue
		}
		body := strings.TrimPrefix(trimmed, "# ")
		// Only uncomment lines that look like assignments or table headers.
		if strings.Contains(body, " = ") || strings.HasPrefix(body, "[") {
			b.WriteString(body + "\n")
			continue
		}
		b.WriteString(line + "\n")
	}

	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, path)

	res, err := config.Load()
	if err != nil {
		t.Fatalf("uncommented starter config does not parse: %v\n%s", err, b.String())
	}
	if len(res.Warnings) != 0 {
		t.Errorf("uncommented starter config has unknown keys: %v", res.Warnings)
	}
}
