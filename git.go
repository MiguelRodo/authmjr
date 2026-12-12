package authmjr

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

const (
	githubHost       = "github.com"
	githubHelper     = `!f() { if [ "$1" = "get" ]; then token="$(tr -d '\r\n' < "$HOME/.config/setupmjr/auth/github.token" 2>/dev/null)" || exit 1; [ -n "$token" ] || exit 1; printf 'username=x-access-token\npassword=%s\n' "$token"; fi; }; f`
	githubEnvHelper  = `!f() { if [ "$1" = "get" ]; then token="${GH_TOKEN:-${GITHUB_PAT:-${GITHUB_TOKEN:-}}}"; [ -n "$token" ] || exit 1; printf 'username=x-access-token\npassword=%s\n' "$token"; fi; }; f`
	githubBlockStart = "# setupmjr-github-token:start"
	githubBlockEnd   = "# setupmjr-github-token:end"
)

// runCommand runs a command and returns its standard output and error.
func runCommand(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// SetupGitAuth uses a persistent GitHub CLI login where available. A terminal
// is required to start browser authentication or add Projects access.
func (opts Options) SetupGitAuth(scope string) error {
	env := opts.Env
	if env == "" {
		env = DetectEnvironment()
	}
	interactive := !opts.NonInteractive && term.IsTerminal(int(os.Stdin.Fd()))
	if used, err := opts.tryGitHubHelper(env, scope, interactive); used {
		return err
	}
	return opts.SetupGitAuthText(scope)
}

// Never let a forwarded token mask the stored account or block a gh login.
func ghCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("gh", args...)
	cmd.Env = withoutGitHubTokenEnv(os.Environ())
	return cmd
}

// Once the user starts OAuth, cancellation or failure must not silently
// switch to a different credential or prompt for a PAT.
func (opts Options) tryGitHubHelper(env, scope string, interactive bool) (bool, error) {
	if env == EnvHPC {
		return false, nil
	}
	if env == EnvCodespace || (env == EnvDevcontainer && hasEnv("GH_TOKEN", "GITHUB_PAT", "GITHUB_TOKEN")) {
		return true, opts.setupGitAuthCodespace(scope)
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return false, nil
	}
	loggedIn := ghCommand("auth", "status", "--hostname", githubHost).Run() == nil
	if !loggedIn && !interactive {
		return false, nil
	}
	if interactive {
		var cmd *exec.Cmd
		if !loggedIn {
			cmd = ghCommand("auth", "login", "--hostname", githubHost, "--web", "--git-protocol", "https", "--scopes", "project")
		} else {
			// A missing header (for example a fine-grained PAT) gives no evidence
			// about Projects permissions. Do not replace such a credential.
			headers, err := ghCommand("api", "--hostname", githubHost, "--include", "--silent", "user").Output()
			present, known := projectScope(string(headers))
			if err != nil || !known {
				fmt.Fprintln(os.Stderr, "Could not verify Projects access. Check gh auth status before editing projects.")
			} else if !present {
				cmd = ghCommand("auth", "refresh", "--hostname", githubHost, "--scopes", "project")
			}
		}
		if cmd != nil {
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				return true, fmt.Errorf("GitHub CLI authorization failed: %w", err)
			}
		}
	}
	return true, setupGitAuthGh(scope)
}

func projectScope(headers string) (present, known bool) {
	for _, line := range strings.Split(headers, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(key, "X-OAuth-Scopes") {
			for _, scope := range strings.Split(value, ",") {
				if strings.TrimSpace(scope) == "project" {
					return true, true
				}
			}
			return false, true
		}
	}
	return false, false
}

func setupGitAuthGh(scope string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if scope == "--global" {
		cmd := ghCommand("auth", "setup-git", "--hostname", githubHost)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("configure Git to use GitHub CLI credentials: %w", err)
		}
	} else if err := configureGitHubHelper(scope, "!gh auth git-credential"); err != nil {
		return err
	}

	if err := scrubLegacyGitHubCredentials(home); err != nil {
		return err
	}
	if err := removeGitHubTokenShellWiring(home); err != nil {
		return err
	}

	fmt.Println("Configured Git to use the GitHub CLI login.")
	return nil
}

// setupGitAuthCodespace configures GitHub authentication for environments where
// tokens are injected via environment variables (e.g. GitHub Codespaces or
// forwarded Dev Containers). It resets inherited repo-scoped Git helpers and
// wires GH_TOKEN/GITHUB_PAT fallbacks in login.sh without writing token files.
func (opts Options) setupGitAuthCodespace(scope string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if err := scrubLegacyGitHubCredentials(home); err != nil {
		return err
	}
	if err := opts.wireGitHubEnvFallback(home); err != nil {
		return err
	}
	if err := configureGitHubHelper(scope, githubEnvHelper); err != nil {
		return err
	}

	fmt.Println("Configured GitHub authentication using environment token fallback.")
	return nil
}

// SetupGitAuthText keeps the headless/HPC fallback while storing the PAT only
// once. The old command name remains for compatibility, but the token itself is
// no longer embedded in login.sh or any shell startup file.
func (opts Options) SetupGitAuthText(scope string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	token, err := resolveGitHubToken(home)
	if err != nil {
		return err
	}
	if err := storeGitHubToken(home, token); err != nil {
		return err
	}
	if err := scrubLegacyGitHubCredentials(home); err != nil {
		return err
	}
	if err := opts.wireGitHubTokenEnv(home); err != nil {
		return err
	}
	if err := configureGitHubHelper(scope, githubHelper); err != nil {
		return err
	}

	fmt.Printf("Configured GitHub authentication using %s\n", githubTokenPath(home))
	return nil
}

// configureGitHubHelper resets inherited credential helpers for github.com in
// the selected Git config scope and sets helper as the active helper.
func configureGitHubHelper(scope, helper string) error {
	const key = "credential.https://github.com.helper"
	// Git accumulates helpers across scopes. An empty entry resets earlier helpers for this host.
	if _, err := runCommand("git", "config", scope, "--replace-all", key, ""); err != nil {
		return fmt.Errorf("reset inherited GitHub credential helpers: %w", err)
	}
	if _, err := runCommand("git", "config", scope, "--add", key, helper); err != nil {
		return fmt.Errorf("configure GitHub credential helper: %w", err)
	}
	return nil
}

func resolveGitHubToken(home string) (string, error) {
	if token := explicitGitHubTokenEnv(); token != "" {
		return validateGitHubToken(token)
	}

	if tokenBytes, err := os.ReadFile(githubTokenPath(home)); err == nil {
		if token := strings.TrimSpace(string(tokenBytes)); token != "" {
			return validateGitHubToken(token)
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("read GitHub token: %w", err)
	}

	if token := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); token != "" {
		return validateGitHubToken(token)
	}

	fmt.Fprint(os.Stderr, "GitHub token: ")
	var tokenBytes []byte
	var err error
	if term.IsTerminal(int(os.Stdin.Fd())) {
		tokenBytes, err = term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
	} else {
		line, readErr := bufio.NewReader(os.Stdin).ReadString('\n')
		tokenBytes = []byte(line)
		err = readErr
		if err == io.EOF && len(tokenBytes) > 0 {
			err = nil
		}
	}
	if err != nil {
		return "", fmt.Errorf("read GitHub token: %w", err)
	}
	return validateGitHubToken(strings.TrimSpace(string(tokenBytes)))
}

func explicitGitHubTokenEnv() string {
	if token := strings.TrimSpace(os.Getenv("GITHUB_PAT")); token != "" {
		return token
	}
	return strings.TrimSpace(os.Getenv("GH_TOKEN"))
}

// validateToken ensures a token is non-empty and free of whitespace/control chars.
func validateToken(name, token string) (string, error) {
	if token == "" {
		return "", fmt.Errorf("%s cannot be empty", name)
	}
	for _, r := range token {
		if r <= 0x20 || r == 0x7f {
			return "", fmt.Errorf("%s cannot contain whitespace or control characters", name)
		}
	}
	return token, nil
}

func validateGitHubToken(token string) (string, error) {
	return validateToken("GitHub token", token)
}

func githubTokenPath(home string) string {
	return tokenPath(home, "github.token")
}

// tokenPath returns the protected token file path under ~/.config/setupmjr/auth/.
func tokenPath(home, filename string) string {
	return filepath.Join(home, ".config", "setupmjr", "auth", filename)
}

// storeTokenFile writes a token to ~/.config/setupmjr/auth/<filename> with
// 0700 directory and 0600 file permissions.
func storeTokenFile(home, filename, token string) error {
	path := tokenPath(home, filename)
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("credential must be a regular file: %s", filename)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create setupmjr auth directory: %w", err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return fmt.Errorf("secure setupmjr auth directory: %w", err)
	}
	return writePrivateFile(path, token+"\n")
}

func storeGitHubToken(home, token string) error {
	return storeTokenFile(home, "github.token", token)
}

const githubEnvFallbackBlock = `if [ -z "${GITHUB_PAT:-}" ]; then
    if [ -n "${GH_TOKEN:-}" ]; then
        export GITHUB_PAT="$GH_TOKEN"
    elif [ -n "${GITHUB_TOKEN:-}" ]; then
        export GITHUB_PAT="$GITHUB_TOKEN"
    fi
fi
if [ -z "${GH_TOKEN:-}" ]; then
    if [ -n "${GITHUB_PAT:-}" ]; then
        export GH_TOKEN="$GITHUB_PAT"
    elif [ -n "${GITHUB_TOKEN:-}" ]; then
        export GH_TOKEN="$GITHUB_TOKEN"
    fi
fi`

// wireGitHubEnvFallback installs a managed block in Bash and Zsh login.sh files
// that derives GITHUB_PAT from GH_TOKEN (then GITHUB_TOKEN) and GH_TOKEN from
// GITHUB_PAT (then GITHUB_TOKEN) when unset.
func (opts Options) wireGitHubEnvFallback(home string) error {
	return opts.wireGitHubBlock(home, githubEnvFallbackBlock)
}

func (opts Options) wireGitHubTokenEnv(home string) error {
	block := `if [ -r "$HOME/.config/setupmjr/auth/github.token" ]; then
    _setupmjr_gh_token="$(tr -d '\r\n' < "$HOME/.config/setupmjr/auth/github.token" 2>/dev/null)"
    if [ -n "$_setupmjr_gh_token" ]; then
        [ -z "${GH_TOKEN:-}" ] && export GH_TOKEN="$_setupmjr_gh_token"
        [ -z "${GITHUB_PAT:-}" ] && export GITHUB_PAT="$_setupmjr_gh_token"
    fi
    unset _setupmjr_gh_token
fi
` + githubEnvFallbackBlock
	return opts.wireGitHubBlock(home, block)
}

func (opts Options) wireGitHubBlock(home, block string) error {
	for _, shellName := range []string{"bash", "zsh"} {
		// Migrate the short-lived direct rc wiring from setupmjr #53.
		rcPath := filepath.Join(home, fmt.Sprintf(".%src", shellName))
		if err := removeManagedBlock(rcPath, githubBlockStart, githubBlockEnd); err != nil {
			return fmt.Errorf("remove legacy %s GitHub token environment: %w", rcPath, err)
		}

	}
	return opts.wireTokenBlock(home, githubBlockStart, githubBlockEnd, block)
}

func removeGitHubTokenShellWiring(home string) error {
	for _, shellName := range []string{"bash", "zsh"} {
		paths := []string{
			filepath.Join(home, fmt.Sprintf(".%src", shellName)),
			filepath.Join(home, fmt.Sprintf(".%src.d", shellName), "login.sh"),
		}
		for _, path := range paths {
			if err := removeManagedBlock(path, githubBlockStart, githubBlockEnd); err != nil {
				return fmt.Errorf("remove %s GitHub token environment: %w", path, err)
			}
		}
	}
	return nil
}

func scrubLegacyGitHubCredentials(home string) error {
	for _, path := range []string{
		filepath.Join(home, ".bashrc.d", "login.sh"),
		filepath.Join(home, ".zshrc.d", "login.sh"),
	} {
		content, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read legacy credential file %s: %w", path, err)
		}

		lines := strings.Split(string(content), "\n")
		cleaned := make([]string, 0, len(lines))
		changed := false
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "GH_TOKEN=") || strings.HasPrefix(trimmed, "GITHUB_USERNAME=") {
				changed = true
				continue
			}
			cleaned = append(cleaned, line)
		}
		if changed {
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(strings.Join(cleaned, "\n")), info.Mode().Perm()); err != nil {
				return fmt.Errorf("remove legacy GitHub credentials from %s: %w", path, err)
			}
		}
	}
	return nil
}

// upsertManagedBlock inserts or replaces a marker-delimited block in path.
func upsertManagedBlock(path, startMarker, endMarker, block string) error {
	contentBytes, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	content := string(contentBytes)
	start := strings.Index(content, startMarker)
	end := strings.Index(content, endMarker)
	if (start >= 0) != (end >= 0) || end < start {
		return fmt.Errorf("malformed managed block")
	}

	managed := startMarker + "\n" + block + "\n" + endMarker
	if start >= 0 {
		end += len(endMarker)
		content = content[:start] + managed + content[end:]
	} else {
		if content != "" && !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		if content != "" {
			content += "\n"
		}
		content += managed + "\n"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0644)
}

// removeManagedBlock removes a marker-delimited block from path if present.
func removeManagedBlock(path, startMarker, endMarker string) error {
	contentBytes, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	content := string(contentBytes)
	start := strings.Index(content, startMarker)
	end := strings.Index(content, endMarker)
	if start < 0 && end < 0 {
		return nil
	}
	if start < 0 || end < 0 || end < start {
		return fmt.Errorf("malformed managed block")
	}
	end += len(endMarker)
	for end < len(content) && content[end] == '\n' {
		end++
	}
	content = content[:start] + content[end:]
	return os.WriteFile(path, []byte(content), 0644)
}

func withoutGitHubTokenEnv(env []string) []string {
	filtered := make([]string, 0, len(env))
	for _, item := range env {
		if strings.HasPrefix(item, "GH_TOKEN=") || strings.HasPrefix(item, "GITHUB_TOKEN=") || strings.HasPrefix(item, "GITHUB_PAT=") {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}
