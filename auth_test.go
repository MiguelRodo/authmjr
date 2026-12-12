package authmjr

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSetupAuthHPCStoresProtectedTokensAndScrubsLegacy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GH_TOKEN", "ghp-hpc-secret")
	t.Setenv("GITHUB_PAT", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("HF_TOKEN", "hf-hpc-secret")
	t.Setenv("HF_PAT", "")
	t.Setenv("ZENODO_TOKEN", "zen-hpc-secret")

	// Seed a legacy login.sh with plaintext HF and Zenodo tokens.
	legacyLogin := filepath.Join(home, ".bashrc.d", "login.sh")
	if err := os.MkdirAll(filepath.Dir(legacyLogin), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyLogin, []byte("KEEP_ME=1\nHF_PAT=\"old-hf\"\nZENODO_TOKEN=\"old-zen\"\n"), 0755); err != nil {
		t.Fatal(err)
	}

	err := SetupAuth(Options{
		Env:            EnvHPC,
		GitHub:         true,
		HF:             true,
		Zenodo:         true,
		NonInteractive: true,
		Scope:          "--global",
	})
	if err != nil {
		t.Fatalf("SetupAuth(hpc): %v", err)
	}

	wantFiles := map[string]string{
		"github.token":      "ghp-hpc-secret",
		"huggingface.token": "hf-hpc-secret",
		"zenodo.token":      "zen-hpc-secret",
	}
	for name, want := range wantFiles {
		p := filepath.Join(home, ".config", "setupmjr", "auth", name)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if got := strings.TrimSpace(string(b)); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0600 {
				t.Fatalf("%s mode = %o, want 600", name, info.Mode().Perm())
			}
		}
	}

	for _, shellName := range []string{"bash", "zsh"} {
		loginBytes, err := os.ReadFile(filepath.Join(home, "."+shellName+"rc.d", "login.sh"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(loginBytes)
		for _, secret := range []string{"ghp-hpc-secret", "hf-hpc-secret", "zen-hpc-secret", "old-hf", "old-zen"} {
			if strings.Contains(text, secret) {
				t.Fatalf("%s login.sh leaked secret %q", shellName, secret)
			}
		}
		for _, marker := range []string{hfBlockStart, zenodoBlockStart} {
			if strings.Count(text, marker) != 1 {
				t.Fatalf("%s login.sh marker %s count = %d, want 1", shellName, marker, strings.Count(text, marker))
			}
		}
	}
	bashLogin, _ := os.ReadFile(legacyLogin)
	if !strings.Contains(string(bashLogin), "KEEP_ME=1") {
		t.Fatal("unrelated content in bash login.sh was removed")
	}
}

func TestSetupAuthCodespaceWiresGitHubPatFallbackPrecedence(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell precedence check")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	if err := SetupAuth(Options{
		Env:            EnvCodespace,
		GitHub:         true,
		NonInteractive: true,
		Scope:          "--global",
	}); err != nil {
		t.Fatalf("SetupAuth(codespace): %v", err)
	}

	loginPath := filepath.Join(home, ".bashrc.d", "login.sh")

	// Case 1: GH_TOKEN takes precedence over GITHUB_TOKEN for GITHUB_PAT.
	cmd := exec.Command("bash", "-c", `. "$1" && printf '%s|%s' "$GH_TOKEN" "$GITHUB_PAT"`, "_", loginPath)
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GH_TOKEN=broad-gh", "GITHUB_TOKEN=scoped-cs"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash case 1 failed: %v (%s)", err, out)
	}
	if string(out) != "broad-gh|broad-gh" {
		t.Fatalf("case 1 got %q, want broad-gh|broad-gh", out)
	}

	// Case 2: Only GITHUB_TOKEN present -> populates both GH_TOKEN and GITHUB_PAT.
	cmd = exec.Command("bash", "-c", `. "$1" && printf '%s|%s' "$GH_TOKEN" "$GITHUB_PAT"`, "_", loginPath)
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GITHUB_TOKEN=scoped-cs"}
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash case 2 failed: %v (%s)", err, out)
	}
	if string(out) != "scoped-cs|scoped-cs" {
		t.Fatalf("case 2 got %q, want scoped-cs|scoped-cs", out)
	}
}

func TestSetupAuthNonInteractiveSkipsImplicitMissingAndErrorsExplicitMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_PAT", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("HF_TOKEN", "")
	t.Setenv("HF_PAT", "")
	t.Setenv("ZENODO_TOKEN", "")

	// Implicit all-services in non-interactive mode skips missing tokens cleanly.
	if err := SetupAuth(Options{Env: EnvHPC, NonInteractive: true}); err != nil {
		t.Fatalf("implicit non-interactive SetupAuth: %v", err)
	}

	// Explicit --zenodo with no token errors in non-interactive mode.
	if err := SetupAuth(Options{Env: EnvHPC, Zenodo: true, NonInteractive: true}); err == nil {
		t.Fatal("expected error for explicit --zenodo with no token in non-interactive mode")
	}
}

func TestSetupAuthSuffixedTokenCoexistsWithDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	t.Setenv("HF_TOKEN", "hf-default")
	t.Setenv("HF_PAT", "")
	t.Setenv("HF_TOKEN_PROJR", "hf-projr-scoped")
	t.Setenv("HF_PAT_PROJR", "")

	if err := SetupAuth(Options{Env: EnvHPC, HF: true, NonInteractive: true}); err != nil {
		t.Fatalf("default HF: %v", err)
	}
	if err := SetupAuth(Options{Env: EnvHPC, HF: true, Suffix: "projr", NonInteractive: true}); err != nil {
		t.Fatalf("suffixed HF: %v", err)
	}

	scopedPath := filepath.Join(home, ".config", "setupmjr", "auth", "huggingface_projr.token")
	b, err := os.ReadFile(scopedPath)
	if err != nil {
		t.Fatalf("read scoped token: %v", err)
	}
	if got := strings.TrimSpace(string(b)); got != "hf-projr-scoped" {
		t.Fatalf("scoped token = %q, want hf-projr-scoped", got)
	}

	loginBytes, err := os.ReadFile(filepath.Join(home, ".bashrc.d", "login.sh"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(loginBytes)
	if !strings.Contains(text, "# setupmjr-hf-token:start") || !strings.Contains(text, "# setupmjr-hf-token-projr:start") {
		t.Fatalf("expected both default and suffixed HF blocks in login.sh:\n%s", text)
	}
	if !strings.Contains(text, "HF_TOKEN_PROJR") {
		t.Fatalf("expected HF_TOKEN_PROJR export in login.sh:\n%s", text)
	}
}

func TestSetupOpenAISharedCredentials(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	t.Setenv("OPENAI_API_KEY", "fake-default-key")
	t.Setenv("OPENAI_API_KEY_PRO", "fake-pro-key")
	t.Setenv("OPENAI_API_KEY_MISSING", "")
	for _, suffix := range []string{"", "pro", "pro"} {
		if err := SetupAuth(Options{Env: EnvHPC, OpenAI: true, Suffix: suffix, NonInteractive: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetupAuth(Options{Env: EnvHPC, OpenAI: true, Suffix: "missing", NonInteractive: true}); err == nil {
		t.Fatal("missing suffix accepted the default key")
	}
	for name, want := range map[string]string{"openai.token": "fake-default-key", "openai_pro.token": "fake-pro-key"} {
		path := filepath.Join(home, ".config", "setupmjr", "auth", name)
		b, err := os.ReadFile(path)
		if err != nil || strings.TrimSpace(string(b)) != want {
			t.Fatalf("incorrect credential in %s: %v", name, err)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("credential %s must have mode 0600", name)
			}
		}
	}
	for _, shellName := range []string{"bash", "zsh"} {
		path := filepath.Join(home, "."+shellName+"rc.d", "login.sh")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		content := string(b)
		for _, marker := range []string{"# setupmjr-openai-token:start", "# setupmjr-openai-token-pro:start"} {
			if strings.Count(content, marker) != 1 {
				t.Fatalf("missing or duplicated marker %s", marker)
			}
		}
		if strings.Contains(content, "fake-default-key") || strings.Contains(content, "fake-pro-key") {
			t.Fatal("literal credential in shell startup")
		}
		if shellName == "bash" && runtime.GOOS != "windows" {
			if _, err := exec.LookPath("bash"); err == nil {
				cmd := exec.Command("bash", "--noprofile", "--norc", "-c", `. "$1"; test "$OPENAI_API_KEY" = fake-default-key && test "$OPENAI_API_KEY_PRO" = fake-pro-key`, "_", path)
				cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("loader failed: %v (%s)", err, out)
				}
				cmd = exec.Command("bash", "--noprofile", "--norc", "-c", `. "$1"; test "$OPENAI_API_KEY" = fake-alias && test "$OPENAI_API_KEY_PRO" = fake-pro-key`, "_", path)
				cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "OPENAI_KEY=fake-alias"}
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("alias precedence failed: %v (%s)", err, out)
				}
			}
		}
	}
}

func TestRunRejectsLinkedToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HF_TOKEN_TEAM", "fake-replacement")
	path := tokenPath(home, "huggingface_team.token")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "other")
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skip(err)
	}
	if err := Run("authmjr", []string{"--env", "hpc", "--hf", "--suffix", "team", "--non-interactive"}, nil); err == nil {
		t.Fatal("accepted linked credential")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "original" {
		t.Fatal("changed existing credential")
	}
}

func TestDesktopAndScheduler(t *testing.T) {
	for _, v := range []string{"SLURM_CLUSTER_NAME", "SLURM_JOB_ID", "PBS_ENVIRONMENT"} {
		t.Setenv(v, "")
	}
	if got := detectHost(); got != EnvDesktop {
		t.Fatalf("plain host detected as %s", got)
	}
	t.Setenv("SLURM_JOB_ID", "123")
	if got := detectHost(); got != EnvHPC {
		t.Fatalf("job detected as %s", got)
	}
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses sh")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home+":"+os.Getenv("PATH"))
	t.Setenv("GH_TOKEN", "ephemeral-test")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if err := os.WriteFile(filepath.Join(home, "gh"), []byte(`#!/bin/sh
[ -z "${GH_TOKEN:-}" ] || exit 1
echo "$*" >> "$HOME/calls"
`), 0700); err != nil {
		t.Fatal(err)
	}
	if err := SetupAuth(Options{Env: "desktop", GitHub: true, NonInteractive: true}); err != nil {
		t.Fatal(err)
	}
	if calls, err := os.ReadFile(filepath.Join(home, "calls")); err != nil || !strings.Contains(string(calls), "auth setup-git") {
		t.Fatalf("gh calls %q (%v)", calls, err)
	}
	if _, err := os.Stat(githubTokenPath(home)); !os.IsNotExist(err) {
		t.Fatal("unexpected token file")
	}
}
