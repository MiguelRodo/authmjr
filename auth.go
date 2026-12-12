package authmjr

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

const (
	EnvDesktop      = "desktop"
	EnvWSL          = "wsl"
	EnvHPC          = "hpc"
	EnvDevcontainer = "devcontainer"
	EnvCodespace    = "codespace"

	hfBlockStart     = "# setupmjr-hf-token:start"
	hfBlockEnd       = "# setupmjr-hf-token:end"
	zenodoBlockStart = "# setupmjr-zenodo-token:start"
	zenodoBlockEnd   = "# setupmjr-zenodo-token:end"
)

// Options controls authentication behaviour.
type Options struct {
	// PrepareShell optionally wires startup files before each login.sh update.
	PrepareShell    func(string) error
	Env             string
	GitHub          bool
	HF              bool
	Zenodo          bool
	OpenAI          bool
	S3              bool
	Profile         string
	Tokens          []string
	AccessKeyEnv    string
	SecretKeyEnv    string
	SessionTokenEnv string
	Suffix          string
	NonInteractive  bool
	Scope           string
}

// DetectEnvironment infers the current runtime environment.
func DetectEnvironment() string {
	if strings.EqualFold(os.Getenv("CODESPACES"), "true") {
		return EnvCodespace
	}
	if strings.EqualFold(os.Getenv("REMOTE_CONTAINERS"), "true") ||
		strings.EqualFold(os.Getenv("DEVCONTAINER"), "true") {
		return EnvDevcontainer
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return EnvDevcontainer
	}
	if os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" {
		return EnvWSL
	}
	if b, err := os.ReadFile("/proc/version"); err == nil {
		lower := strings.ToLower(string(b))
		if strings.Contains(lower, "microsoft") || strings.Contains(lower, "wsl") {
			return EnvWSL
		}
	}
	return detectHost()
}

func detectHost() string {
	if os.Getenv("SLURM_CLUSTER_NAME") != "" || os.Getenv("SLURM_JOB_ID") != "" || os.Getenv("PBS_ENVIRONMENT") != "" {
		return EnvHPC
	}
	return EnvDesktop
}

// ValidateEnvironment checks that env is one of the supported environments.
func ValidateEnvironment(env string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(env)) {
	case EnvDesktop:
		return EnvDesktop, nil
	case EnvWSL:
		return EnvWSL, nil
	case EnvHPC:
		return EnvHPC, nil
	case EnvDevcontainer:
		return EnvDevcontainer, nil
	case EnvCodespace:
		return EnvCodespace, nil
	default:
		return "", fmt.Errorf("unknown environment %q (expected desktop, wsl, hpc, devcontainer, or codespace)", env)
	}
}

// SetupAuth configures authentication for GitHub, Hugging Face, Zenodo, OpenAI, S3 and named tokens.
func SetupAuth(opts Options) error {
	if opts.Scope == "" {
		opts.Scope = "--global"
	}
	interactive := !opts.NonInteractive && term.IsTerminal(int(os.Stdin.Fd()))
	if opts.Profile != "" && !opts.S3 {
		return fmt.Errorf("--profile requires --s3")
	}
	if err := opts.validateNames(); err != nil {
		return err
	}
	if opts.S3 {
		if opts.Profile == "" {
			opts.Profile = "default"
		}
		if err := validateS3Profile(opts.Profile); err != nil {
			return err
		}
	}
	builtIn := opts.GitHub || opts.HF || opts.Zenodo || opts.OpenAI
	explicit := builtIn || opts.S3 || len(opts.Tokens) > 0
	env := strings.TrimSpace(opts.Env)
	if env == "" {
		detected := DetectEnvironment()
		if interactive && (builtIn || !explicit) {
			env = promptLine(fmt.Sprintf("Environment [desktop/wsl/hpc/devcontainer/codespace] (default: %s): ", detected), detected)
		} else {
			env = detected
		}
	}
	var err error
	env, err = ValidateEnvironment(env)
	if err != nil {
		return err
	}

	suffix, err := NormalizeSuffix(opts.Suffix)
	if err != nil {
		return err
	}

	if !explicit {
		opts.GitHub = true
		opts.HF = true
		opts.Zenodo = true
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	if opts.GitHub {
		if err := opts.setupGitHub(home, env, opts.Scope, suffix, interactive, explicit); err != nil {
			return err
		}
	}
	if opts.HF {
		if err := opts.setupHF(home, env, suffix, interactive, explicit); err != nil {
			return err
		}
	}
	if opts.Zenodo {
		if err := opts.setupZenodo(home, env, suffix, interactive, explicit); err != nil {
			return err
		}
	}
	if opts.OpenAI {
		if err := opts.setupOpenAI(home, suffix, interactive); err != nil {
			return err
		}
	}
	for _, name := range opts.Tokens {
		if err := opts.setupNamedToken(home, name, interactive); err != nil {
			return err
		}
	}
	if opts.S3 {
		return opts.setupS3(home, interactive)
	}
	return nil
}

// NormalizeSuffix validates and uppercases an optional token suffix (e.g. "projr" -> "PROJR").
func NormalizeSuffix(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "_")
	if s == "" {
		return "", nil
	}
	s = strings.ToUpper(s)
	for _, r := range s {
		if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return "", fmt.Errorf("invalid token suffix %q (use only letters, digits, and underscores)", raw)
		}
	}
	return s, nil
}

func suffixedEnv(base, suffix string) string {
	if suffix == "" {
		return base
	}
	return base + "_" + suffix
}

func suffixedFile(base, suffix string) string {
	if suffix == "" {
		return base + ".token"
	}
	return base + "_" + strings.ToLower(suffix) + ".token"
}

func suffixedMarkers(base, suffix string) (string, string) {
	tag := base + "-token"
	if suffix != "" {
		tag += "-" + strings.ToLower(suffix)
	}
	return fmt.Sprintf("# setupmjr-%s:start", tag), fmt.Sprintf("# setupmjr-%s:end", tag)
}

func (opts Options) setupGitHub(home, env, scope, suffix string, interactive, explicit bool) error {
	// Suffixed GitHub tokens (e.g. GH_TOKEN_PROJR) are project-scoped env tokens
	// and do not overwrite the global github.com Git credential helper.
	if suffix != "" {
		return opts.setupScopedGitHub(home, env, suffix, interactive, explicit)
	}
	switch env {
	case EnvCodespace:
		return opts.setupGitAuthCodespace(scope)
	case EnvDevcontainer:
		if hasEnv("GH_TOKEN", "GITHUB_PAT", "GITHUB_TOKEN") {
			return opts.setupGitAuthCodespace(scope)
		}
		return opts.setupGitHubStandardOrFile(home, scope, interactive, explicit, false)
	case EnvDesktop:
		return opts.setupGitHubStandardOrFile(home, scope, interactive, explicit, false)
	case EnvWSL:
		if gcm := findWindowsGCM(); gcm != "" {
			if err := configureGitHubHelper(scope, gcm); err != nil {
				return err
			}
			fmt.Printf("Configured Git to use Windows Git Credential Manager (%s)\n", gcm)
			return nil
		}
		return opts.setupGitHubStandardOrFile(home, scope, interactive, explicit, false)
	case EnvHPC:
		return opts.setupGitHubStandardOrFile(home, scope, interactive, explicit, true)
	default:
		return fmt.Errorf("unsupported environment: %s", env)
	}
}

func (opts Options) setupScopedGitHub(home, env, suffix string, interactive, explicit bool) error {
	ghVar := suffixedEnv("GH_TOKEN", suffix)
	patVar := suffixedEnv("GITHUB_PAT", suffix)
	startMarker, endMarker := suffixedMarkers("github", suffix)

	if env == EnvCodespace && hasEnv(ghVar, patVar) {
		block := fmt.Sprintf(`if [ -z "${%s:-}" ] && [ -n "${%s:-}" ]; then
    export %s="$%s"
fi
if [ -z "${%s:-}" ] && [ -n "${%s:-}" ]; then
    export %s="$%s"
fi`, patVar, ghVar, patVar, ghVar, ghVar, patVar, ghVar, patVar)
		if err := opts.wireTokenBlock(home, startMarker, endMarker, block); err != nil {
			return err
		}
		fmt.Printf("Configured %s/%s environment fallback.\n", ghVar, patVar)
		return nil
	}

	filename := suffixedFile("github", suffix)
	label := fmt.Sprintf("GitHub token (%s)", suffix)
	token, ok, err := resolveToken(home, label, filename, []string{patVar, ghVar}, interactive, explicit)
	if err != nil {
		return err
	}
	if !ok {
		fmt.Printf("Skipping %s.\n", label)
		return nil
	}
	if err := storeTokenFile(home, filename, token); err != nil {
		return err
	}
	block := fmt.Sprintf(`if [ -r "$HOME/.config/setupmjr/auth/%s" ]; then
    _setupmjr_tok="$(tr -d '\r\n' < "$HOME/.config/setupmjr/auth/%s" 2>/dev/null)"
    if [ -n "$_setupmjr_tok" ]; then
        [ -z "${%s:-}" ] && export %s="$_setupmjr_tok"
        [ -z "${%s:-}" ] && export %s="$_setupmjr_tok"
    fi
    unset _setupmjr_tok
fi`, filename, filename, ghVar, ghVar, patVar, patVar)
	if err := opts.wireTokenBlock(home, startMarker, endMarker, block); err != nil {
		return err
	}
	fmt.Printf("Configured %s using %s\n", label, tokenPath(home, filename))
	return nil
}

func (opts Options) setupGitHubStandardOrFile(home, scope string, interactive, explicit, forceFile bool) error {
	if !forceFile {
		if err := setupGitAuthGh(scope); err == nil {
			return nil
		}
	}

	// Check non-prompt sources first so we don't prompt unnecessarily or block in non-interactive mode.
	if hasEnv("GITHUB_PAT", "GH_TOKEN", "GITHUB_TOKEN") || hasNonEmptyFile(tokenPath(home, "github.token")) {
		return opts.SetupGitAuthText(scope)
	}
	if !interactive {
		if !explicit {
			fmt.Println("Skipping GitHub auth (no token found in environment or ~/.config/setupmjr/auth/github.token).")
			return nil
		}
		return fmt.Errorf("no GitHub token available in non-interactive mode; set GH_TOKEN or GITHUB_PAT")
	}

	prompt := "GitHub token (leave blank to skip): "
	if explicit {
		prompt = "GitHub token: "
	}
	token, err := readSecret(prompt)
	if err != nil {
		return err
	}
	if token == "" {
		if !explicit {
			fmt.Println("Skipping GitHub auth.")
			return nil
		}
		return fmt.Errorf("GitHub token cannot be empty")
	}
	if _, err := validateToken("GitHub token", token); err != nil {
		return err
	}
	if err := storeTokenFile(home, "github.token", token); err != nil {
		return err
	}
	return opts.SetupGitAuthText(scope)
}

func (opts Options) setupHF(home, env, suffix string, interactive, explicit bool) error {
	tokVar := suffixedEnv("HF_TOKEN", suffix)
	patVar := suffixedEnv("HF_PAT", suffix)
	startMarker, endMarker := suffixedMarkers("hf", suffix)

	if env == EnvCodespace && hasEnv(tokVar, patVar) {
		block := fmt.Sprintf(`if [ -z "${%s:-}" ] && [ -n "${%s:-}" ]; then
    export %s="$%s"
fi
if [ -z "${%s:-}" ] && [ -n "${%s:-}" ]; then
    export %s="$%s"
fi`, tokVar, patVar, tokVar, patVar, patVar, tokVar, patVar, tokVar)
		if err := opts.wireTokenBlock(home, startMarker, endMarker, block); err != nil {
			return err
		}
		fmt.Printf("Configured %s/%s environment token fallback.\n", tokVar, patVar)
		return nil
	}

	filename := suffixedFile("huggingface", suffix)
	label := "Hugging Face token"
	if suffix != "" {
		label = fmt.Sprintf("Hugging Face token (%s)", suffix)
	}
	token, ok, err := resolveToken(home, label, filename, []string{tokVar, patVar}, interactive, explicit)
	if err != nil {
		return err
	}
	if !ok {
		fmt.Printf("Skipping %s.\n", label)
		return nil
	}
	if err := storeTokenFile(home, filename, token); err != nil {
		return err
	}
	if suffix == "" {
		if err := scrubLegacyAssignments(home, []string{"HF_PAT=", "HF_TOKEN="}); err != nil {
			return err
		}
	}
	block := fmt.Sprintf(`if [ -r "$HOME/.config/setupmjr/auth/%s" ]; then
    _setupmjr_hf_token="$(tr -d '\r\n' < "$HOME/.config/setupmjr/auth/%s" 2>/dev/null)"
    if [ -n "$_setupmjr_hf_token" ]; then
        [ -z "${%s:-}" ] && export %s="$_setupmjr_hf_token"
        [ -z "${%s:-}" ] && export %s="$_setupmjr_hf_token"
    fi
    unset _setupmjr_hf_token
fi`, filename, filename, patVar, patVar, tokVar, tokVar)
	if err := opts.wireTokenBlock(home, startMarker, endMarker, block); err != nil {
		return err
	}
	fmt.Printf("Configured %s using %s\n", label, tokenPath(home, filename))
	return nil
}

func (opts Options) setupZenodo(home, env, suffix string, interactive, explicit bool) error {
	tokVar := suffixedEnv("ZENODO_TOKEN", suffix)
	startMarker, endMarker := suffixedMarkers("zenodo", suffix)

	if env == EnvCodespace && hasEnv(tokVar) {
		fmt.Printf("%s already present in environment.\n", tokVar)
		return nil
	}

	filename := suffixedFile("zenodo", suffix)
	label := "Zenodo token"
	if suffix != "" {
		label = fmt.Sprintf("Zenodo token (%s)", suffix)
	}
	token, ok, err := resolveToken(home, label, filename, []string{tokVar}, interactive, explicit)
	if err != nil {
		return err
	}
	if !ok {
		fmt.Printf("Skipping %s.\n", label)
		return nil
	}
	if err := storeTokenFile(home, filename, token); err != nil {
		return err
	}
	if suffix == "" {
		if err := scrubLegacyAssignments(home, []string{"ZENODO_TOKEN="}); err != nil {
			return err
		}
	}
	block := fmt.Sprintf(`if [ -r "$HOME/.config/setupmjr/auth/%s" ]; then
    _setupmjr_zenodo_token="$(tr -d '\r\n' < "$HOME/.config/setupmjr/auth/%s" 2>/dev/null)"
    if [ -n "$_setupmjr_zenodo_token" ]; then
        [ -z "${%s:-}" ] && export %s="$_setupmjr_zenodo_token"
    fi
    unset _setupmjr_zenodo_token
fi`, filename, filename, tokVar, tokVar)
	if err := opts.wireTokenBlock(home, startMarker, endMarker, block); err != nil {
		return err
	}
	fmt.Printf("Configured %s using %s\n", label, tokenPath(home, filename))
	return nil
}

// OpenAICredential identifies the environment variable and shared token file
// for a normalized suffix. The default credential has no suffix.
func OpenAICredential(suffix string) (envVar, filename string) {
	return suffixedEnv("OPENAI_API_KEY", suffix), suffixedFile("openai", suffix)
}

func (opts Options) setupOpenAI(home, suffix string, interactive bool) error {
	tokVar, filename := OpenAICredential(suffix)
	label := "OpenAI API key"
	if suffix != "" {
		label += " (" + suffix + ")"
	}
	envVars := []string{tokVar}
	if suffix == "" {
		envVars = append(envVars, "OPENAI_KEY")
	}
	start, end := suffixedMarkers("openai", suffix)
	return opts.storeExport(home, label, filename, envVars, start, end, interactive)
}

func (opts Options) storeExport(home, label, filename string, envVars []string, startMarker, endMarker string, interactive bool) error {
	tokVar := envVars[0]
	path := tokenPath(home, filename)
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("credential must be a regular file: %s", filename)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	token, _, err := resolveToken(home, label, filename, envVars, interactive, true)
	if err != nil {
		return err
	}
	if err := storeTokenFile(home, filename, token); err != nil {
		return err
	}
	block := fmt.Sprintf(`if [ -z "${%[1]s:-}" ] && [ -f "$HOME/.config/setupmjr/auth/%[2]s" ] && [ ! -L "$HOME/.config/setupmjr/auth/%[2]s" ] && [ -r "$HOME/.config/setupmjr/auth/%[2]s" ]; then
    _setupmjr_token="$(cat "$HOME/.config/setupmjr/auth/%[2]s")" || _setupmjr_token=""
    if [ -n "$_setupmjr_token" ]; then
        export %[1]s="$_setupmjr_token"
    fi
    unset _setupmjr_token
fi`, tokVar, filename)
	if len(envVars) > 1 && envVars[1] == "OPENAI_KEY" {
		block = `if [ -z "${OPENAI_API_KEY:-}" ] && [ -n "${OPENAI_KEY:-}" ]; then
    export OPENAI_API_KEY="$OPENAI_KEY"
fi
` + block
	}
	if err := opts.wireTokenBlock(home, startMarker, endMarker, block); err != nil {
		return err
	}
	fmt.Printf("Configured %s using %s\n", label, path)
	return nil
}

func resolveToken(home, label, filename string, envVars []string, interactive, explicit bool) (string, bool, error) {
	for _, name := range envVars {
		if val := strings.TrimSpace(os.Getenv(name)); val != "" {
			v, err := validateToken(label, val)
			return v, err == nil, err
		}
	}
	if b, err := os.ReadFile(tokenPath(home, filename)); err == nil {
		if val := strings.TrimSpace(string(b)); val != "" {
			v, err := validateToken(label, val)
			return v, err == nil, err
		}
	} else if !os.IsNotExist(err) {
		return "", false, fmt.Errorf("read %s: %w", filename, err)
	}

	if !interactive {
		if !explicit {
			return "", false, nil
		}
		return "", false, fmt.Errorf("no %s available in non-interactive mode; set %s", label, strings.Join(envVars, " or "))
	}

	prompt := fmt.Sprintf("%s (leave blank to skip): ", label)
	if explicit {
		prompt = fmt.Sprintf("%s: ", label)
	}
	val, err := readSecret(prompt)
	if err != nil {
		return "", false, err
	}
	if val == "" {
		if !explicit {
			return "", false, nil
		}
		return "", false, fmt.Errorf("%s cannot be empty", label)
	}
	v, err := validateToken(label, val)
	return v, err == nil, err
}

func (opts Options) wireTokenBlock(home, startMarker, endMarker, block string) error {
	// Disable tracing before reading credentials, including pre-existing exports.
	block = `case $- in *x*) set +x; _setupmjr_trace=1 ;; *) _setupmjr_trace=0 ;; esac
` + block + `
if [ "$_setupmjr_trace" = 1 ]; then unset _setupmjr_trace; set -x; else unset _setupmjr_trace; fi`
	for _, shellName := range []string{"bash", "zsh"} {
		if opts.PrepareShell != nil {
			if err := opts.PrepareShell(shellName); err != nil {
				return err
			}
		}
		loginPath := filepath.Join(home, fmt.Sprintf(".%src.d", shellName), "login.sh")
		if err := upsertManagedBlock(loginPath, startMarker, endMarker, block); err != nil {
			return fmt.Errorf("configure %s: %w", loginPath, err)
		}
	}
	return nil
}

func scrubLegacyAssignments(home string, prefixes []string) error {
	for _, path := range []string{
		filepath.Join(home, ".bashrc.d", "login.sh"),
		filepath.Join(home, ".zshrc.d", "login.sh"),
	} {
		content, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		lines := strings.Split(string(content), "\n")
		cleaned := make([]string, 0, len(lines))
		changed := false
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			matched := false
			for _, p := range prefixes {
				if strings.HasPrefix(trimmed, p) {
					matched = true
					break
				}
			}
			if matched {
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
				return fmt.Errorf("scrub legacy tokens in %s: %w", path, err)
			}
		}
	}
	return nil
}

func findWindowsGCM() string {
	candidates := []string{
		"/mnt/c/Program Files/Git/mingw64/bin/git-credential-manager.exe",
		"/mnt/c/Program Files/Git/mingw64/libexec/git-core/git-credential-manager.exe",
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

func hasEnv(names ...string) bool {
	for _, name := range names {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			return true
		}
	}
	return false
}

func hasNonEmptyFile(path string) bool {
	b, err := os.ReadFile(path)
	return err == nil && strings.TrimSpace(string(b)) != ""
}

func promptLine(prompt, fallback string) string {
	fmt.Fprint(os.Stderr, prompt)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && err != io.EOF {
		return fallback
	}
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return fallback
	}
	return trimmed
}

func readSecret(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	var b []byte
	var err error
	if term.IsTerminal(int(os.Stdin.Fd())) {
		b, err = term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
	} else {
		line, readErr := bufio.NewReader(os.Stdin).ReadString('\n')
		b = []byte(line)
		err = readErr
		if err == io.EOF && len(b) > 0 {
			err = nil
		}
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}
