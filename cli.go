package authmjr

import (
	"fmt"
	"strings"
)

// Run parses the arguments for command and configures the requested services.
func Run(command string, args []string, prepareShell func(string) error) error {
	opts, showHelp, err := parseAuthArgs(args)
	if err != nil {
		return err
	}
	if showHelp {
		fmt.Printf(`Usage:
  %s [--env <wsl|hpc|devcontainer|codespace>] [--suffix <NAME>] [-g|--github] [-f|--hf] [-z|--zenodo] [--openai] [--s3 [--profile NAME]] [-ghz] [--non-interactive] [--system|--local] [gh|hf|zenodo|openai|s3 ...]

Configure authentication for GitHub, Hugging Face, Zenodo, OpenAI, and S3.
Use --suffix <NAME> for project-scoped tokens (e.g. --hf --suffix PROJR -> HF_TOKEN_PROJR).
Use --s3 --profile NAME to save AWS-compatible credentials (default profile: default).
If no service flag is specified, only GitHub, Hugging Face, and Zenodo are offered (blank skips in interactive mode).
`, command)
		return nil
	}
	opts.PrepareShell = prepareShell
	return SetupAuth(opts)
}

func parseAuthArgs(args []string) (Options, bool, error) {
	opts := Options{Scope: "--global"}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			return opts, true, nil
		case arg == "--non-interactive":
			opts.NonInteractive = true
		case arg == "--system":
			opts.Scope = "--system"
		case arg == "--local":
			opts.Scope = "--local"
		case arg == "--github" || arg == "--gh":
			opts.GitHub = true
		case arg == "--hf" || arg == "--huggingface":
			opts.HF = true
		case arg == "--zenodo":
			opts.Zenodo = true
		case arg == "--openai":
			opts.OpenAI = true
		case arg == "--s3":
			opts.S3 = true
		case arg == "--profile":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") || args[i+1] == "" {
				return opts, false, fmt.Errorf("--profile requires a name")
			}
			i++
			opts.Profile = args[i]
		case strings.HasPrefix(arg, "--profile="):
			opts.Profile = strings.TrimPrefix(arg, "--profile=")
			if opts.Profile == "" {
				return opts, false, fmt.Errorf("--profile requires a name")
			}
		case arg == "--env":
			if i+1 >= len(args) {
				return opts, false, fmt.Errorf("--env requires a value (wsl, hpc, devcontainer, or codespace)")
			}
			i++
			opts.Env = args[i]
		case strings.HasPrefix(arg, "--env="):
			opts.Env = strings.TrimPrefix(arg, "--env=")
		case arg == "--suffix":
			if i+1 >= len(args) {
				return opts, false, fmt.Errorf("--suffix requires a value (e.g. PROJR)")
			}
			i++
			opts.Suffix = args[i]
		case strings.HasPrefix(arg, "--suffix="):
			opts.Suffix = strings.TrimPrefix(arg, "--suffix=")
		case strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && len(arg) > 1:
			for _, ch := range arg[1:] {
				switch ch {
				case 'g':
					opts.GitHub = true
				case 'f', 'h':
					opts.HF = true
				case 'z':
					opts.Zenodo = true
				default:
					return opts, false, fmt.Errorf("unknown auth flag: -%c", ch)
				}
			}
		case !strings.HasPrefix(arg, "-"):
			switch strings.ToLower(arg) {
			case "gh", "github":
				opts.GitHub = true
			case "hf", "huggingface":
				opts.HF = true
			case "zen", "zenodo":
				opts.Zenodo = true
			case "openai":
				opts.OpenAI = true
			case "s3":
				opts.S3 = true
			default:
				return opts, false, fmt.Errorf("unknown auth service: %s (expected github, hf, zenodo, openai, or s3)", arg)
			}
		default:
			return opts, false, fmt.Errorf("unknown auth flag: %s", arg)
		}
	}
	if opts.Profile != "" && !opts.S3 {
		return opts, false, fmt.Errorf("--profile requires --s3")
	}
	return opts, false, nil
}
