package authmjr

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSetupAuthS3Profiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "test-access")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret")
	t.Setenv("AWS_SESSION_TOKEN", "test-session")
	path := filepath.Join(home, ".aws", "credentials")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	original := "# existing comment\n[other]\naws_access_key_id = other-key\naws_secret_access_key = other-secret\n\n[hf]\n# preserve this\ncustom_setting = value\naws_access_key_id = old-key\naws_secret_access_key = old-secret\naws_session_token = old-session\n"
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	opts := Options{S3: true, Profile: "hf", NonInteractive: true}
	if err := SetupAuth(opts); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# existing comment\n[other]\naws_access_key_id = other-key\naws_secret_access_key = other-secret\n",
		"[hf]\naws_access_key_id = test-access\naws_secret_access_key = test-secret\naws_session_token = test-session\n",
		"# preserve this\ncustom_setting = value\n",
	} {
		if !strings.Contains(string(first), want) {
			t.Fatal("expected profile entry or unrelated content was lost")
		}
	}
	if strings.Contains(string(first), "old-") {
		t.Fatal("old credentials retained")
	}
	if err := SetupAuth(opts); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(path)
	if err != nil || string(first) != string(second) {
		t.Fatal("repeat setup must be idempotent")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("credentials mode = %o, want 600", info.Mode().Perm())
		}
	}
	t.Setenv("AWS_SESSION_TOKEN", "")
	if err := SetupAuth(opts); err != nil {
		t.Fatal(err)
	}
	rotated, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(rotated), "aws_session_token") {
		t.Fatal("stale session token was not removed")
	}
	t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	if err := SetupAuth(opts); err == nil {
		t.Fatal("incomplete credentials should fail")
	}
	t.Setenv("AWS_SECRET_ACCESS_KEY", "injected\n[other]")
	if err := SetupAuth(opts); err == nil {
		t.Fatal("multiline credentials should fail")
	}
	opts.Profile = "invalid]\n[other"
	if err := SetupAuth(opts); err == nil {
		t.Fatal("invalid profile name should fail")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(rotated) != string(after) {
		t.Fatal("invalid input changed credentials file")
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "setupmjr", "auth")); !os.IsNotExist(err) {
		t.Fatal("S3-only setup should not create unrelated token files")
	}
}

func TestSetupAuthS3CustomCredentialsPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "aws-credentials")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", path)
	t.Setenv("AWS_ACCESS_KEY_ID", "test-access")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret")
	t.Setenv("AWS_SESSION_TOKEN", "")
	if err := SetupAuth(Options{S3: true, NonInteractive: true}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "[default]\naws_access_key_id = test-access\naws_secret_access_key = test-secret\n" {
		t.Fatal("expected default profile at custom credentials path")
	}
}
