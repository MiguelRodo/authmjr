package authmjr

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestExactTokenExports(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("case-sensitive environment and POSIX shells")
	}
	home := filepath.Join(t.TempDir(), "test home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AZURE_CLIENT_SECRET", "fake-azure")
	t.Setenv("Azure_Client_Secret", "fake-mixed")
	t.Setenv("OPENAI_API_KEY_PRO", "fake-openai")
	t.Setenv("OPENAI_API_KEY", "fake-default")
	t.Setenv("GITHUB_TOKEN_FOR_X", "fake-scoped")
	t.Setenv("HF_TOKEN", "fake-hf")
	t.Setenv("GH_TOKEN", "fake-github")
	t.Setenv("GITHUB_PAT", "")
	t.Setenv("ZENODO_TOKEN", "fake-zenodo")
	args := []string{"--token", "AZURE_CLIENT_SECRET", "--token=Azure_Client_Secret", "--token", "OPENAI_API_KEY", "--token", "OPENAI_API_KEY_PRO", "--token", "GITHUB_TOKEN_FOR_X", "--non-interactive"}
	for range 2 {
		if err := Run("authmjr", args, nil); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(home, ".config", "setupmjr", "auth")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 5 {
		t.Fatalf("expected five files and no implicit services, got %v (%v)", entries, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gitconfig")); !os.IsNotExist(err) {
		t.Fatal("generic token changed Git config")
	}
	for file, want := range map[string]string{"named-AZURE_CLIENT_SECRET.token": "fake-azure", "openai_pro.token": "fake-openai"} {
		path := filepath.Join(dir, file)
		if b, err := os.ReadFile(path); err != nil || string(b) != want+"\n" {
			t.Fatal("incorrect token file", file)
		}
		if runtime.GOOS != "windows" {
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("insecure token file")
			}
		}
	}
	if err := Run("authmjr", []string{"--env", "hpc", "-ghz", "--non-interactive"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, shell := range []string{"bash", "zsh"} {
		path := filepath.Join(home, "."+shell+"rc.d", "login.sh")
		b, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(b), "fake-") || strings.Count(string(b), "# setupmjr-named-AZURE_CLIENT_SECRET:start") != 1 {
			t.Fatalf("invalid loader for %s: %v", shell, err)
		}
		if _, err := exec.LookPath(shell); err != nil || runtime.GOOS == "windows" {
			continue
		}
		cmd := exec.Command(shell, "-c", `
 set -ex
 . "$1"
 case $- in *x*) set +x ;; *) exit 1 ;; esac
 test "$AZURE_CLIENT_SECRET" = fake-azure
 test "$Azure_Client_Secret" = fake-mixed
 test "$OPENAI_API_KEY" = fake-default
 test "$OPENAI_API_KEY_PRO" = fake-openai
 test "$GITHUB_TOKEN_FOR_X" = fake-scoped
 test "$GH_TOKEN" = fake-github
 test "$HF_TOKEN" = fake-hf
 test "$ZENODO_TOKEN" = fake-zenodo
 export AZURE_CLIENT_SECRET=fake-override
 set -x
 . "$1"
 set +x
 test "$AZURE_CLIENT_SECRET" = fake-override
 `, "_", path)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "OPENAI_KEY=fake-wrong"}
		if out, err := cmd.CombinedOutput(); err != nil || strings.Contains(string(out), "fake-") {
			t.Fatalf("loader failed or leaked a traced secret in %s: %v", shell, err)
		}
	}
}

func TestInvalidNamesBeforeWrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AZURE_SECRET", "fake")
	for _, flag := range []string{"--token", "--access-key-env", "--secret-key-env", "--session-token-env"} {
		if _, _, err := parseAuthArgs([]string{flag + "="}); err == nil {
			t.Errorf("accepted empty %s", flag)
		}
	}
	for _, name := range []string{"", "A;cmd", "\n", "A-B", "1KEY", "$(cmd)", "A=B", "../A", "A[1]", "_setupmjr_token", "PATH", "PS4", "BASH_ENV", "LD_PRELOAD", "GH_TOKEN_TEAM", "HF_PAT", "AWS_SESSION_TOKEN", "AZURE_SECRET"} {
		if err := Run("authmjr", []string{"--non-interactive", "--token", "AZURE_SECRET", "--token", name}, nil); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if err := Run("authmjr", []string{"--token", "AZURE_SECRET", "--suffix", "PRO"}, nil); err == nil {
		t.Fatal("accepted ambiguous suffix")
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatal("invalid options changed files")
	}
}

func TestNamedS3Inputs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "unrelated")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "unrelated")
	t.Setenv("AWS_SESSION_TOKEN", "unrelated")
	t.Setenv("TEAM_ID", "fake-team")
	t.Setenv("Team_Secret", "fake-secret")
	t.Setenv("TEAM_SESSION", "fake-session")
	path := filepath.Join(home, ".aws", "credentials")
	args := []string{"--s3", "--profile=storage", "--access-key-env", "TEAM_ID", "--secret-key-env=Team_Secret", "--non-interactive"}
	withSession := append(args, "--session-token-env", "TEAM_SESSION")
	pair := "[storage]\naws_access_key_id = fake-team\naws_secret_access_key = fake-secret\n"
	for _, tc := range []struct {
		args []string
		want string
	}{{withSession, pair + "aws_session_token = fake-session\n"}, {args, pair}} {
		if err := Run("authmjr", tc.args, nil); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != tc.want {
			t.Fatal("incorrect S3 credential selection")
		}
	}
	t.Setenv("TEAM_SESSION", "")
	if err := Run("authmjr", withSession, nil); err == nil {
		t.Fatal("missing session input silently accepted")
	}
	t.Setenv("Team_Secret", "")
	for _, bad := range [][]string{args, args[1:], {"--s3", "--access-key-env", "TEAM_ID"}, {"--s3", "--session-token-env", "TEAM_SESSION"}, {"--s3", "--access-key-env", "TEAM_ID", "--secret-key-env", "TEAM_ID"}, {"--s3", "--access-key-env", "TEAM_ID", "--secret-key-env", "bad-name"}} {
		if err := Run("authmjr", bad, nil); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != pair {
		t.Fatal("invalid credentials changed the profile")
	}
	if _, err := os.Stat(filepath.Join(home, ".config")); !os.IsNotExist(err) {
		t.Fatal("S3 inputs duplicated as tokens")
	}
}
