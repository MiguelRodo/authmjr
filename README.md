# authmjr

Configure GitHub, Hugging Face, Zenodo, OpenAI and S3 credentials from a
terminal or a Go application. The CLI and package share the credential paths
and account selection used by [setupmjr](https://github.com/MiguelRodo/setupmjr).
Existing users can keep their credentials in place.

## Install or update

On Linux, including WSL and HPC, use the same commands for an upgrade with
the desired [release](https://github.com/MiguelRodo/authmjr/releases) tag.
The download and checksum check finish before replacing the local executable.

```bash
(
  set -eu
  version=v0.1.0
  case "$(uname -m)" in x86_64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; *) exit 1 ;; esac
  archive="authmjr_linux_$arch.tar.gz"
  base="https://github.com/MiguelRodo/authmjr/releases/download/$version"
  mkdir -p "$HOME/.local/bin"
  stage="$(mktemp -d "$HOME/.local/bin/.authmjr.XXXXXXXX")"
  trap 'rm -rf "$stage"' EXIT
  cd "$stage"
  curl -fsSLO "$base/$archive"
  curl -fsSLO "$base/checksums.txt"
  awk -v f="$archive" '$2==f' checksums.txt | sha256sum -c -
  tar -xzf "$archive" authmjr
  ./authmjr --version
  mv -f authmjr "$HOME/.local/bin/authmjr"
)
export PATH="$HOME/.local/bin:$PATH"
```

Alternatively on Linux or macOS with Go 1.25 or newer, run
`GOBIN="$HOME/.local/bin" go install github.com/MiguelRodo/authmjr/cmd/authmjr@v0.1.0`.

## Usage

```sh
authmjr --help
authmjr --env hpc --github
authmjr --hf --suffix TEAM
authmjr --zenodo
authmjr --openai --suffix PRO
authmjr --s3 --profile research
```

Run only the commands you need. Without service flags the CLI offers GitHub,
Hugging Face and Zenodo. It detects HPC, WSL, Dev Containers and Codespaces.
Use Git for GitHub setup. With HPC selected, Git uses a helper that reads
`~/.config/setupmjr/auth/github.token`. Other environments may reuse
forwarded tokens, a persistent gh login or Windows Git Credential Manager.
Git config defaults to global scope. Use `--local` inside a repository for
repository scope. A suffixed GitHub token leaves this helper alone.

For unattended use, add `--non-interactive` and provide credentials through
the environment or existing token files. Supported inputs include `GITHUB_PAT`,
`GH_TOKEN`, `GITHUB_TOKEN`, `HF_TOKEN`, `HF_PAT`, `ZENODO_TOKEN`, `OPENAI_API_KEY`
and its default alias `OPENAI_KEY`. Named accounts use suffixed variables,
for example `OPENAI_API_KEY_PRO` with `--suffix PRO` uses `openai_pro.token`.
Token files under `~/.config/setupmjr/auth` have mode 0600 on POSIX systems.
Use regular files. Avoid shell tracing when loading secrets.

The CLI updates managed exports in `~/.bashrc.d/login.sh` and
`~/.zshrc.d/login.sh`. To load them, run `source ~/.bashrc.d/login.sh` in
Bash or `source ~/.zshrc.d/login.sh` in Zsh. For automatic loading, source
the matching file during startup or use `setupmjr auth` with the same flags.
It also configures shell startup files. The standalone command removes
obsolete managed GitHub blocks during migration. Windows users can run
the Linux build in WSL.

S3 uses `~/.aws/credentials` or `AWS_SHARED_CREDENTIALS_FILE`. Supply
`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and optionally `AWS_SESSION_TOKEN`
for unattended writes. Use `AWS_PROFILE=research` to select the example
profile. The default profile is `default`. Rotating a profile without a
session token removes any previous session token.

## Go package and development

Import `github.com/MiguelRodo/authmjr` and call
`authmjr.SetupAuth(authmjr.Options{HF: true, Suffix: "TEAM", NonInteractive: true})`.
Handle the returned error before relying on the selected credentials.

Run `go test ./...`, `go vet ./...` and `go build ./cmd/authmjr`.
The release workflow tests main and publishes semantic version tags,
Linux and macOS archives and SHA-256 checksums.
