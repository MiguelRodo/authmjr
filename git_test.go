package authmjr

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSetupGitAuthTextStoresOneProtectedTokenWithoutLeakingIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	t.Setenv("GITHUB_PAT", "")
	t.Setenv("GH_TOKEN", "ghp-unit-secret")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	if err := (Options{}).SetupGitAuthText("--global"); err != nil {
		t.Fatalf("SetupGitAuthText: %v", err)
	}

	tokenPath := githubTokenPath(home)
	token, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(token)); got != "ghp-unit-secret" {
		t.Fatalf("stored token = %q", got)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Dir(tokenPath)); err != nil {
			t.Fatal(err)
		} else if got := info.Mode().Perm(); got != 0700 {
			t.Fatalf("auth directory mode = %o, want 700", got)
		}
		if info, err := os.Stat(tokenPath); err != nil {
			t.Fatal(err)
		} else if got := info.Mode().Perm(); got != 0600 {
			t.Fatalf("token mode = %o, want 600", got)
		}
	}

	helper, err := runCommand("git", "config", "--global", "--get", "credential.https://github.com.helper")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(helper, "ghp-unit-secret") {
		t.Fatal("Git config contains the literal token")
	}
	if !strings.Contains(helper, "github.token") {
		t.Fatalf("Git helper does not reference the protected token file: %s", helper)
	}

	for _, shellName := range []string{"bash", "zsh"} {
		if _, err := os.Stat(filepath.Join(home, "."+shellName+"rc")); !os.IsNotExist(err) {
			t.Fatal("standalone command should leave startup files alone")
		}
		loginPath := filepath.Join(home, "."+shellName+"rc.d", "login.sh")
		login, err := os.ReadFile(loginPath)
		if err != nil {
			t.Fatal(err)
		}
		text := string(login)
		if strings.Contains(text, "ghp-unit-secret") {
			t.Fatalf("%s contains the literal token", loginPath)
		}
		if strings.Count(text, githubBlockStart) != 1 {
			t.Fatalf("%s managed block count = %d, want 1", loginPath, strings.Count(text, githubBlockStart))
		}
		if !strings.Contains(text, "github.token") {
			t.Fatalf("%s does not read the protected token file", loginPath)
		}
	}

	if err := (Options{}).SetupGitAuthText("--global"); err != nil {
		t.Fatalf("second SetupGitAuthText: %v", err)
	}
	for _, shellName := range []string{"bash", "zsh"} {
		login, err := os.ReadFile(filepath.Join(home, "."+shellName+"rc.d", "login.sh"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(login), githubBlockStart) != 1 {
			t.Fatalf("%s login.sh duplicated the managed block", shellName)
		}
	}
}

func TestWireGitHubTokenEnvMigratesDirectRCBlockToLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}

	oldBlock := githubBlockStart + "\nold-direct-wiring=yes\n" + githubBlockEnd + "\n"
	for _, rc := range []string{".bashrc", ".zshrc"} {
		if err := os.WriteFile(filepath.Join(home, rc), []byte(oldBlock), 0644); err != nil {
			t.Fatal(err)
		}
	}

	if err := (Options{}).wireGitHubTokenEnv(home); err != nil {
		t.Fatal(err)
	}

	for _, shellName := range []string{"bash", "zsh"} {
		rc, err := os.ReadFile(filepath.Join(home, "."+shellName+"rc"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(rc), githubBlockStart) || strings.Contains(string(rc), "old-direct-wiring") {
			t.Fatalf(".%src retained direct GitHub auth wiring", shellName)
		}
		login, err := os.ReadFile(filepath.Join(home, "."+shellName+"rc.d", "login.sh"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(login), githubBlockStart) != 1 {
			t.Fatalf(".%src.d/login.sh managed block count = %d, want 1", shellName, strings.Count(string(login), githubBlockStart))
		}
	}
}

func TestScrubLegacyGitHubCredentialsPreservesUnrelatedLoginContent(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".bashrc.d", "login.sh")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	before := "KEEP_ME=yes\nGITHUB_USERNAME=\"miguel\"\nGH_TOKEN=\"ghp-old-secret\"\nHF_TOKEN=\"hf-keep\"\n"
	if err := os.WriteFile(path, []byte(before), 0755); err != nil {
		t.Fatal(err)
	}

	if err := scrubLegacyGitHubCredentials(home); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, forbidden := range []string{"GITHUB_USERNAME=", "GH_TOKEN=", "ghp-old-secret"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("legacy GitHub credential remained: %q in %s", forbidden, text)
		}
	}
	for _, want := range []string{"KEEP_ME=yes", `HF_TOKEN="hf-keep"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("unrelated login content was removed: %q", want)
		}
	}
}

func TestWithoutGitHubTokenEnvRemovesOnlyGitHubTokens(t *testing.T) {
	got := withoutGitHubTokenEnv([]string{
		"PATH=/bin",
		"GH_TOKEN=one",
		"GITHUB_TOKEN=two",
		"HF_TOKEN=three",
	})
	joined := strings.Join(got, "\n")
	if strings.Contains(joined, "GH_TOKEN=") || strings.Contains(joined, "GITHUB_TOKEN=") {
		t.Fatalf("GitHub token environment survived filtering: %v", got)
	}
	for _, want := range []string{"PATH=/bin", "HF_TOKEN=three"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("unrelated environment variable missing: %s", want)
		}
	}
}

func TestResolveGitHubTokenPrecedencePreservesSavedTokenOverGitHubToken(t *testing.T) {
	home := t.TempDir()
	if err := storeGitHubToken(home, "saved-durable-pat"); err != nil {
		t.Fatal(err)
	}

	// Saved durable token wins over Codespaces-style GITHUB_TOKEN.
	t.Setenv("GITHUB_PAT", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "ephemeral-codespace-token")
	got, err := resolveGitHubToken(home)
	if err != nil {
		t.Fatalf("resolveGitHubToken: %v", err)
	}
	if got != "saved-durable-pat" {
		t.Fatalf("got %q, want saved-durable-pat", got)
	}

	// Explicit GITHUB_PAT wins over GH_TOKEN and saved file.
	t.Setenv("GITHUB_PAT", "explicit-pat")
	t.Setenv("GH_TOKEN", "explicit-gh")
	got, err = resolveGitHubToken(home)
	if err != nil {
		t.Fatalf("resolveGitHubToken: %v", err)
	}
	if got != "explicit-pat" {
		t.Fatalf("got %q, want explicit-pat", got)
	}
}

func TestValidateGitHubTokenRejectsWhitespaceAndControlChars(t *testing.T) {
	for _, bad := range []string{"", "has space", "line1\nline2", "tab\there"} {
		if _, err := validateGitHubToken(bad); err == nil {
			t.Fatalf("expected error for token %q", bad)
		}
	}
	if got, err := validateGitHubToken("ghp_valid123"); err != nil || got != "ghp_valid123" {
		t.Fatalf("valid token rejected: %q, %v", got, err)
	}
}

func TestGitHubLoginAndProjects(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh uses sh")
	}
	for _, tc := range []struct {
		name, env, auth, header, want string
		interactive, fail             bool
	}{
		{"new", EnvDesktop, "no", "", "auth login --hostname github.com --web --git-protocol https --scopes project", true, false},
		{"refresh", EnvWSL, "yes", "X-Oauth-Scopes: repo, read:project", "auth refresh --hostname github.com --scopes project", true, false},
		{"ready", EnvDesktop, "yes", "X-OAuth-Scopes: project, repo", "", true, false},
		{"unknown", EnvDesktop, "yes", "", "", true, false},
		{"noninteractive", EnvDesktop, "yes", "X-OAuth-Scopes: repo", "", false, false},
		{"cancel", EnvDesktop, "no", "", "auth login", true, true},
		{"cluster", EnvHPC, "yes", "", "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			t.Setenv("PATH", home+":"+os.Getenv("PATH"))
			t.Setenv("GH_TOKEN", "fake-forwarded")
			t.Setenv("GITHUB_TOKEN", "fake-forwarded")
			t.Setenv("GITHUB_PAT", "fake-forwarded")
			t.Setenv("SIGNED_IN", tc.auth)
			t.Setenv("HEADERS", tc.header)
			t.Setenv("CASE", tc.name)
			if err := os.WriteFile(filepath.Join(home, "gh"), []byte(`#!/bin/sh
echo "$*" >> "$HOME/calls"
[ -z "${GH_TOKEN:-}${GITHUB_TOKEN:-}${GITHUB_PAT:-}" ] || exit 99
case "$1 $2" in
 "auth status") [ "$SIGNED_IN" = yes ];;
 "api --hostname") echo "$HEADERS";;
 "auth login"|"auth refresh") [ "$CASE" != cancel ];;
 "auth setup-git") exit 0;;
 *) exit 88;;
esac
`), 0700); err != nil {
				t.Fatal(err)
			}
			err := (Options{}).setupGitHub(home, tc.env, "--global", "", tc.interactive, true)
			if (err != nil) != tc.fail {
				t.Fatalf("unexpected result %v", err)
			}
			log, _ := os.ReadFile(filepath.Join(home, "calls"))
			calls := string(log)
			_, statErr := os.Stat(githubTokenPath(home))
			if tc.env == EnvHPC {
				if len(log) > 0 || statErr != nil {
					t.Fatalf("HPC used gh or missed text setup: %q, %v", log, statErr)
				}
				return
			}
			if !os.IsNotExist(statErr) {
				t.Fatal("unexpected PAT fallback")
			}
			if !strings.Contains(calls, tc.want) || (tc.want == "" && (strings.Contains(calls, "auth login") || strings.Contains(calls, "auth refresh"))) || strings.Contains(calls, "auth setup-git") == tc.fail || (!tc.interactive && strings.Contains(calls, "api ")) {
				t.Fatalf("unexpected gh calls: %s", calls)
			}
		})
	}
}
