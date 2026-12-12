package authmjr

import (
	"fmt"
	"regexp"
	"strings"
)

var envName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")

// Validate all names before changing credentials or shell configuration.
func (opts Options) validateNames() error {
	customS3 := opts.AccessKeyEnv != "" || opts.SecretKeyEnv != "" || opts.SessionTokenEnv != ""
	if customS3 && (!opts.S3 || opts.AccessKeyEnv == "" || opts.SecretKeyEnv == "") {
		return fmt.Errorf("custom S3 names require --s3, --access-key-env and --secret-key-env together")
	}
	if len(opts.Tokens) > 0 && opts.Suffix != "" {
		return fmt.Errorf("--token specifies the entire name and cannot be combined with --suffix")
	}
	seen := map[string]bool{"OPENAI_API_KEY": opts.OpenAI, "ZENODO_TOKEN": opts.Zenodo}
	for _, name := range []string{opts.AccessKeyEnv, opts.SecretKeyEnv, opts.SessionTokenEnv} {
		if name == "" {
			continue
		}
		if !envName.MatchString(name) || seen[name] || name == "AWS_SHARED_CREDENTIALS_FILE" {
			return fmt.Errorf("S3 input names must be distinct environment variable names")
		}
		seen[name] = true
	}
	for _, name := range opts.Tokens {
		if !envName.MatchString(name) {
			return fmt.Errorf("--token requires an environment variable name, not a value")
		}
		if seen[name] {
			return fmt.Errorf("duplicate credential name %s", name)
		}
		seen[name] = true
		if err := validateExport(name); err != nil {
			return err
		}
	}
	return nil
}

func validateExport(name string) error {
	// Don't overwrite shell control variables, loader state or credentials with aliases.
	switch name {
	case "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN":
		return fmt.Errorf("use --s3 for %s", name)
	case "GITHUB_TOKEN":
		return fmt.Errorf("use --github for %s", name)
	case "OPENAI_KEY":
		return fmt.Errorf("use --openai for %s", name)
	}
	for base, flag := range map[string]string{"GH_TOKEN": "--github", "GITHUB_PAT": "--github", "HF_TOKEN": "--hf", "HF_PAT": "--hf"} {
		if name == base {
			return fmt.Errorf("use %s for %s", flag, name)
		}
		if suffix, ok := strings.CutPrefix(name, base+"_"); ok && suffix != "" && suffix == strings.ToUpper(suffix) {
			return fmt.Errorf("use %s --suffix %s for %s", flag, suffix, name)
		}
	}
	upper := strings.ToUpper(name)
	switch upper {
	case "_", "HOME", "PATH", "CDPATH", "FPATH", "MANPATH", "IFS", "SHELL", "ENV", "ZDOTDIR",
		"PWD", "OLDPWD", "USER", "LOGNAME", "PS0", "PS1", "PS2", "PS3", "PS4", "PROMPT",
		"PROMPT_COMMAND", "RPROMPT", "RPS1", "RPS2", "BASHOPTS", "SHELLOPTS", "HISTFILE",
		"HISTCONTROL", "HISTSIZE", "RANDOM", "SECONDS", "LINENO", "UID", "EUID", "PPID",
		"OPTIND", "SHLVL", "MAIL", "MAILPATH", "LANG", "TERM", "TMPDIR", "GLOBIGNORE",
		"AWS_SHARED_CREDENTIALS_FILE", "STATUS", "ZSH_VERSION", "GIT_SSH_COMMAND":
		return fmt.Errorf("%s is reserved for shell or application configuration", name)
	}
	for _, prefix := range []string{"_SETUPMJR_", "BASH_", "ZSH_", "LD_", "DYLD_", "LC_"} {
		if strings.HasPrefix(upper, prefix) {
			return fmt.Errorf("%s is a reserved environment variable", name)
		}
	}
	return nil
}

func (opts Options) setupNamedToken(home, name string, interactive bool) error {
	filename := "named-" + name + ".token"
	// Preserve case even on case-insensitive filesystems.
	if name != strings.ToUpper(name) {
		filename = fmt.Sprintf("exact-%x.token", name)
	}
	start, end := "# setupmjr-named-"+name+":start", "# setupmjr-named-"+name+":end"
	if name == strings.ToUpper(name) {
		for base, service := range map[string]string{"OPENAI_API_KEY": "openai", "ZENODO_TOKEN": "zenodo"} {
			suffix, ok := strings.CutPrefix(name, base+"_")
			if name == base {
				suffix = ""
			} else if !ok || suffix == "" {
				continue
			}
			if service == "zenodo" {
				return opts.setupZenodo(home, EnvHPC, suffix, interactive, true)
			}
			filename = suffixedFile(service, suffix)
			start, end = suffixedMarkers(service, suffix)
			break
		}
	}
	return opts.storeExport(home, name, filename, []string{name}, start, end, interactive)
}
