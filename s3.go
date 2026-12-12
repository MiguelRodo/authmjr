package authmjr

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

var s3ProfileName = regexp.MustCompile("^[A-Za-z0-9_.-]+$")

func validateS3Profile(profile string) error {
	if !s3ProfileName.MatchString(profile) {
		return fmt.Errorf("invalid S3 profile name (use letters, digits, periods, underscores, or hyphens)")
	}
	return nil
}

func (opts Options) setupS3(home string, interactive bool) error {
	profile := opts.Profile
	var access, secret, session string
	if opts.AccessKeyEnv != "" {
		access = os.Getenv(opts.AccessKeyEnv)
		secret = os.Getenv(opts.SecretKeyEnv)
		if access == "" || secret == "" {
			return fmt.Errorf("S3 requires both %s and %s", opts.AccessKeyEnv, opts.SecretKeyEnv)
		}
		if opts.SessionTokenEnv != "" {
			session = os.Getenv(opts.SessionTokenEnv)
			if session == "" {
				return fmt.Errorf("S3 requires %s", opts.SessionTokenEnv)
			}
		}
	} else if interactive {
		var err error
		access, err = readSecret("S3 access key ID: ")
		if err != nil {
			return err
		}
		secret, err = readSecret("S3 secret access key: ")
		if err != nil {
			return err
		}
		session, err = readSecret("S3 session token (leave blank for long-lived credentials): ")
		if err != nil {
			return err
		}
	} else {
		access = os.Getenv("AWS_ACCESS_KEY_ID")
		secret = os.Getenv("AWS_SECRET_ACCESS_KEY")
		session = os.Getenv("AWS_SESSION_TOKEN")
	}
	if access == "" || secret == "" {
		return fmt.Errorf("S3 requires both AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY (or interactive input)")
	}
	for _, value := range []string{access, secret, session} {
		if strings.IndexFunc(value, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r)
		}) >= 0 {
			return fmt.Errorf("S3 credentials must not contain whitespace or control characters")
		}
	}
	path := os.Getenv("AWS_SHARED_CREDENTIALS_FILE")
	if path == "" {
		path = filepath.Join(home, ".aws", "credentials")
	}
	if err := storeS3Profile(path, profile, access, secret, session); err != nil {
		return err
	}
	fmt.Printf("Configured S3 credentials profile %q in %s\n", profile, path)
	return nil
}

// Update just the selected profile's credential keys, keeping other entries
// and comments. Remove stale session tokens when rotating to long-lived keys.
func updateS3Profile(content, profile, access, secret, session string) (string, error) {
	newline := "\n"
	if strings.Contains(content, "\r\n") {
		newline = "\r\n"
	}
	keys := "aws_access_key_id = " + access + newline +
		"aws_secret_access_key = " + secret + newline
	if session != "" {
		keys += "aws_session_token = " + session + newline
	}
	var out strings.Builder
	inProfile, found := false, false
	for _, line := range strings.SplitAfter(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			end := strings.IndexByte(trimmed, ']')
			if end < 0 {
				return "", fmt.Errorf("invalid section header in AWS credentials file")
			}
			inProfile = trimmed[1:end] == profile
			if inProfile {
				if found {
					return "", fmt.Errorf("duplicate S3 profile in AWS credentials file")
				}
				found = true
				out.WriteString(line)
				if !strings.HasSuffix(line, "\n") {
					out.WriteString(newline)
				}
				out.WriteString(keys)
				continue
			}
		}
		if inProfile {
			if i := strings.IndexAny(trimmed, "=:"); i >= 0 {
				switch strings.ToLower(strings.TrimSpace(trimmed[:i])) {
				case "aws_access_key_id", "aws_secret_access_key", "aws_session_token", "aws_security_token":
					continue
				}
			}
		}
		out.WriteString(line)
	}
	if !found {
		if content != "" {
			if !strings.HasSuffix(content, "\n") {
				out.WriteString(newline)
			}
			out.WriteString(newline)
		}
		out.WriteString("[" + profile + "]" + newline + keys)
	}
	return out.String(), nil
}

func storeS3Profile(path, profile, access, secret, session string) error {
	var content []byte
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("AWS credentials path must be a regular file: %s", path)
		}
		content, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	updated, err := updateS3Profile(string(content), profile, access, secret, session)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return writePrivateFile(path, updated)
}

func writePrivateFile(path, updated string) error {
	// Write a private temporary file and replace only after a successful write.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".setupmjr-credentials-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(updated); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
