package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquemanduca/mia/internal/domain"
)

func mapLookup(env map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}
}

func TestStoreDefaultPathPrecedence(t *testing.T) {
	homeFn := func() (string, error) { return "/home/tester", nil }

	s1 := NewStore(mapLookup(map[string]string{
		EnvConfig:         "/custom/mia.yaml",
		"XDG_CONFIG_HOME": "/xdg",
	}), homeFn)
	got, err := s1.DefaultPath()
	if err != nil || got != "/custom/mia.yaml" {
		t.Fatalf("got %q, err %v; want /custom/mia.yaml", got, err)
	}

	s2 := NewStore(mapLookup(map[string]string{
		"XDG_CONFIG_HOME": "/xdg",
	}), homeFn)
	got, err = s2.DefaultPath()
	if err != nil || got != "/xdg/mia/config.yaml" {
		t.Fatalf("got %q, err %v; want /xdg/mia/config.yaml", got, err)
	}

	s3 := NewStore(mapLookup(map[string]string{}), homeFn)
	got, err = s3.DefaultPath()
	if err != nil || got != "/home/tester/.config/mia/config.yaml" {
		t.Fatalf("got %q, err %v; want /home/tester/.config/mia/config.yaml", got, err)
	}

	got, err = s1.ResolvePath("  /flag/mia.yaml  ")
	if err != nil || got != "/flag/mia.yaml" {
		t.Fatalf("ResolvePath explicit = %q, err %v; want /flag/mia.yaml", got, err)
	}
	got, err = s1.ResolvePath("   ")
	if err != nil || got != "/custom/mia.yaml" {
		t.Fatalf("ResolvePath blank = %q, err %v; want /custom/mia.yaml", got, err)
	}
	got, err = s2.ResolvePath("")
	if err != nil || got != "/xdg/mia/config.yaml" {
		t.Fatalf("ResolvePath fallback xdg = %q, err %v; want /xdg/mia/config.yaml", got, err)
	}
	got, err = s3.ResolvePath("")
	if err != nil || got != "/home/tester/.config/mia/config.yaml" {
		t.Fatalf("ResolvePath fallback home = %q, err %v; want /home/tester/.config/mia/config.yaml", got, err)
	}
}

func TestStoreSaveLoadPermissionsAndOverrides(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "mia", "config.yaml")

	store := NewStore(mapLookup(map[string]string{}), func() (string, error) { return dir, nil })

	// Loading missing file returns empty config.
	empty, resolvedPath, err := store.Load(cfgPath)
	if err != nil {
		t.Fatalf("load missing config: %v", err)
	}
	if resolvedPath != cfgPath || empty.URL != "" || empty.Token != "" {
		t.Fatalf("unexpected missing config result: %+v (%s)", empty, resolvedPath)
	}

	// Save with Bearer prefix should strip prefix and set 0600 permissions.
	if err := store.Save(cfgPath, Config{
		URL:    "https://pb.example.com",
		Token:  "Bearer jwt-from-file",
		Email:  "agent@example.com",
		UserID: "usr_1",
	}); err != nil {
		t.Fatalf("save config: %v", err)
	}

	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat config: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("config file mode = %o, want 0600", mode)
	}

	loaded, _, err := store.Load(cfgPath)
	if err != nil {
		t.Fatalf("load saved config: %v", err)
	}
	if loaded.Token != "jwt-from-file" {
		t.Fatalf("loaded token = %q, want jwt-from-file", loaded.Token)
	}

	// Env + flag overrides.
	overrideStore := NewStore(mapLookup(map[string]string{
		EnvURL:      "https://env.example.com",
		EnvToken:    "Bearer jwt-from-env",
		EnvEmail:    "env@example.com",
		EnvPassword: "secret",
	}), func() (string, error) { return dir, nil })

	eff, err := overrideStore.Effective(cfgPath, "https://flag.example.com")
	if err != nil {
		t.Fatalf("effective config: %v", err)
	}
	if eff.URL != "https://flag.example.com" {
		t.Errorf("URL = %q, want flag override", eff.URL)
	}
	if eff.Token != "jwt-from-env" || eff.TokenSource != "env" {
		t.Errorf("Token = %q (source %q), want jwt-from-env (env)", eff.Token, eff.TokenSource)
	}
	if eff.Email != "env@example.com" || eff.Password != "secret" {
		t.Errorf("unexpected email/password: %q / %q", eff.Email, eff.Password)
	}
}

func TestProjectFileTraversalAndWrite(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}

	path, err := WriteProjectFile(root, "my-app", false)
	if err != nil {
		t.Fatalf("write project file: %v", err)
	}
	if path != filepath.Join(root, ProjectFileName) {
		t.Fatalf("written path = %q", path)
	}

	// Conflict without --force.
	if _, err := WriteProjectFile(root, "other-app", false); domain.ExitCodeOf(err) != domain.ExitConflict {
		t.Fatalf("expected conflict error, got %v", err)
	}

	// Overwrite with --force.
	if _, err := WriteProjectFile(root, "renamed-app", true); err != nil {
		t.Fatalf("overwrite with force: %v", err)
	}

	slug, foundPath, found, err := FindProjectFile(nested)
	if err != nil || !found {
		t.Fatalf("find project file: found=%v err=%v", found, err)
	}
	if slug != "renamed-app" || foundPath != path {
		t.Fatalf("got slug=%q path=%q, want renamed-app / %s", slug, foundPath, path)
	}

	// Missing file returns found=false.
	emptyDir := t.TempDir()
	_, _, found, err = FindProjectFile(emptyDir)
	if err != nil || found {
		t.Fatalf("expected not found in empty dir, got found=%v err=%v", found, err)
	}
}

func TestResolveWriteAndReadScopes(t *testing.T) {
	root := t.TempDir()
	if _, err := WriteProjectFile(root, "file-proj", false); err != nil {
		t.Fatalf("write .mia.yaml: %v", err)
	}
	emptyDir := t.TempDir()

	// Write precedence: flag > env > .mia.yaml
	s, err := ResolveWriteScope("flag-proj", false, mapLookup(map[string]string{EnvProject: "env-proj"}), root)
	if err != nil || s.Kind != domain.ScopeProject || s.ProjectSlug != "flag-proj" {
		t.Fatalf("flag precedence failed: %+v err=%v", s, err)
	}
	s, err = ResolveWriteScope("", false, mapLookup(map[string]string{EnvProject: "env-proj"}), root)
	if err != nil || s.Kind != domain.ScopeProject || s.ProjectSlug != "env-proj" {
		t.Fatalf("env precedence failed: %+v err=%v", s, err)
	}
	s, err = ResolveWriteScope("", false, mapLookup(map[string]string{}), root)
	if err != nil || s.Kind != domain.ScopeProject || s.ProjectSlug != "file-proj" {
		t.Fatalf("file precedence failed: %+v err=%v", s, err)
	}
	// Write global
	s, err = ResolveWriteScope("", true, mapLookup(map[string]string{EnvProject: "env-proj"}), root)
	if err != nil || s.Kind != domain.ScopeGlobal {
		t.Fatalf("global write failed: %+v err=%v", s, err)
	}
	// Write conflicts & missing
	if _, err := ResolveWriteScope("a", true, mapLookup(map[string]string{}), emptyDir); domain.ExitCodeOf(err) != domain.ExitUsage {
		t.Fatalf("expected usage error for --project + --global, got %v", err)
	}
	if _, err := ResolveWriteScope("", false, mapLookup(map[string]string{}), emptyDir); domain.ExitCodeOf(err) != domain.ExitUsage {
		t.Fatalf("expected usage error for missing write scope, got %v", err)
	}

	// Read scopes
	r, err := ResolveReadScope("", false, true, false, mapLookup(map[string]string{}), root)
	if err != nil || r.Kind != domain.ScopeProjectAndGlobal || r.ProjectSlug != "file-proj" {
		t.Fatalf("include-global failed: %+v err=%v", r, err)
	}
	r, err = ResolveReadScope("", true, false, false, mapLookup(map[string]string{}), root)
	if err != nil || r.Kind != domain.ScopeGlobal {
		t.Fatalf("global read failed: %+v err=%v", r, err)
	}
	r, err = ResolveReadScope("", false, false, true, mapLookup(map[string]string{}), emptyDir)
	if err != nil || r.Kind != domain.ScopeAll {
		t.Fatalf("all read failed: %+v err=%v", r, err)
	}
	// Read conflicts & missing
	conflicts := []struct {
		proj             string
		global, inc, all bool
	}{
		{"p", true, false, false},
		{"", true, true, false},
		{"p", false, false, true},
		{"", true, false, true},
		{"", false, true, true},
		{"", false, false, false},
	}
	for _, tc := range conflicts {
		if _, err := ResolveReadScope(tc.proj, tc.global, tc.inc, tc.all, mapLookup(map[string]string{}), emptyDir); domain.ExitCodeOf(err) != domain.ExitUsage {
			t.Errorf("ResolveReadScope(%+v) expected usage error, got %v", tc, err)
		}
	}
}

func TestStoreWriteOutputConfigAndEnv(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	homeFn := func() (string, error) { return dir, nil }

	baseStore := NewStore(mapLookup(map[string]string{}), homeFn)

	// Default Effective() is compact when unset/missing.
	eff, err := baseStore.Effective(cfgPath, "")
	if err != nil {
		t.Fatalf("effective default: %v", err)
	}
	if eff.WriteOutput != WriteOutputCompact {
		t.Fatalf("default WriteOutput = %q, want %q", eff.WriteOutput, WriteOutputCompact)
	}

	// Save normalizes whitespace/case and round-trips through Load/Effective.
	if err := baseStore.Save(cfgPath, Config{URL: "https://pb.example.com", WriteOutput: " FULL "}); err != nil {
		t.Fatalf("save write_output: %v", err)
	}
	loaded, _, err := baseStore.Load(cfgPath)
	if err != nil {
		t.Fatalf("load write_output: %v", err)
	}
	if loaded.WriteOutput != WriteOutputFull {
		t.Fatalf("loaded WriteOutput = %q, want %q", loaded.WriteOutput, WriteOutputFull)
	}
	eff, err = baseStore.Effective(cfgPath, "")
	if err != nil {
		t.Fatalf("effective full from config: %v", err)
	}
	if eff.WriteOutput != WriteOutputFull {
		t.Fatalf("effective WriteOutput = %q, want %q", eff.WriteOutput, WriteOutputFull)
	}

	// Env overrides config.yaml (full -> compact).
	envCompactStore := NewStore(mapLookup(map[string]string{EnvWriteOutput: "compact"}), homeFn)
	eff, err = envCompactStore.Effective(cfgPath, "")
	if err != nil {
		t.Fatalf("effective env compact override: %v", err)
	}
	if eff.WriteOutput != WriteOutputCompact {
		t.Fatalf("effective WriteOutput = %q, want %q", eff.WriteOutput, WriteOutputCompact)
	}

	// Env overrides config.yaml (compact -> full).
	if err := baseStore.Save(cfgPath, Config{URL: "https://pb.example.com", WriteOutput: WriteOutputCompact}); err != nil {
		t.Fatalf("save compact: %v", err)
	}
	envFullStore := NewStore(mapLookup(map[string]string{EnvWriteOutput: " FULL "}), homeFn)
	eff, err = envFullStore.Effective(cfgPath, "")
	if err != nil {
		t.Fatalf("effective env full override: %v", err)
	}
	if eff.WriteOutput != WriteOutputFull {
		t.Fatalf("effective WriteOutput = %q, want %q", eff.WriteOutput, WriteOutputFull)
	}

	// Invalid env returns ExitUsage.
	envBadStore := NewStore(mapLookup(map[string]string{EnvWriteOutput: "verbose"}), homeFn)
	if _, err := envBadStore.Effective(cfgPath, ""); domain.ExitCodeOf(err) != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for invalid %s, got %v", EnvWriteOutput, err)
	}

	// Invalid Save returns ExitUsage.
	if err := baseStore.Save(cfgPath, Config{WriteOutput: "verbose"}); domain.ExitCodeOf(err) != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for Save invalid WriteOutput, got %v", err)
	}

	// Invalid config.yaml returns ExitUsage on Load and Effective.
	if err := os.WriteFile(cfgPath, []byte("write_output: noisy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := baseStore.Load(cfgPath); domain.ExitCodeOf(err) != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for invalid config write_output on Load, got %v", err)
	}
	if _, err := baseStore.Effective(cfgPath, ""); domain.ExitCodeOf(err) != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for invalid config write_output on Effective, got %v", err)
	}
}
