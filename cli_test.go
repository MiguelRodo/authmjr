package authmjr

import "testing"

func TestParseAuthArgs(t *testing.T) {
	opts, help, err := parseAuthArgs([]string{"--env", "hpc", "-ghz", "--non-interactive"})
	if err != nil || help {
		t.Fatalf("parseAuthArgs(-ghz) = (%+v, %v, %v)", opts, help, err)
	}
	if opts.Env != "hpc" || !opts.GitHub || !opts.HF || !opts.Zenodo || !opts.NonInteractive {
		t.Fatalf("unexpected opts: %+v", opts)
	}

	_, help, err = parseAuthArgs([]string{"-h"})
	if err != nil || !help {
		t.Fatalf("parseAuthArgs(-h) should request help, got help=%v err=%v", help, err)
	}

	opts, help, err = parseAuthArgs([]string{"hf", "zenodo", "--env=codespace", "--suffix", "PROJR"})
	if err != nil || help {
		t.Fatalf("parseAuthArgs(positional) = (%+v, %v, %v)", opts, help, err)
	}
	if opts.Env != "codespace" || opts.Suffix != "PROJR" || opts.GitHub || !opts.HF || !opts.Zenodo {
		t.Fatalf("unexpected positional opts: %+v", opts)
	}
}

func TestParseS3AuthArgs(t *testing.T) {
	for _, args := range [][]string{
		{"--s3", "--profile", "hf"},
		{"s3", "--profile=hf"},
	} {
		opts, help, err := parseAuthArgs(args)
		if err != nil || help || !opts.S3 || opts.Profile != "hf" || opts.HF || opts.GitHub || opts.Zenodo {
			t.Fatalf("unexpected S3 options: %+v, help=%v, err=%v", opts, help, err)
		}
	}
	for _, args := range [][]string{
		{"--profile", "hf"},
		{"--s3", "--profile"},
		{"--s3", "--profile="},
	} {
		if _, _, err := parseAuthArgs(args); err == nil {
			t.Fatalf("expected an error for %v", args)
		}
	}
}

func TestParseOpenAIAuthArgs(t *testing.T) {
	for _, service := range []string{"--openai", "openai"} {
		opts, help, err := parseAuthArgs([]string{service, "--suffix", "PRO"})
		if err != nil || help || !opts.OpenAI || opts.Suffix != "PRO" || opts.GitHub || opts.HF || opts.Zenodo || opts.S3 {
			t.Fatalf("unexpected OpenAI options: %+v, help=%v, err=%v", opts, help, err)
		}
	}
}
