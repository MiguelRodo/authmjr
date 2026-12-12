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
  version=v0.4.0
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
`GOBIN="$HOME/.local/bin" go install github.com/MiguelRodo/authmjr/cmd/authmjr@v0.4.0`.

## Usage

```sh
authmjr --help
authmjr --env hpc --github
authmjr --hf --suffix TEAM
authmjr --zenodo
authmjr --openai --suffix PRO
authmjr --s3 --profile research
```

Run only the commands you need. Without service flags or `--token` the CLI offers GitHub,
Hugging Face and Zenodo. After checking Codespaces, Dev Containers, WSL and
scheduler variables, it defaults to `desktop`. On desktops and WSL, interactive GitHub setup
uses GitHub CLI when available. It starts browser login for a new account
and requests the `project` scope for editing GitHub Projects. An existing
OAuth login without that scope uses `gh auth refresh`. Cancelling OAuth
stops setup. Non-interactive runs never start login or refresh. On a cluster login node
without scheduler variables, pass `--env hpc` explicitly.

GitHub requires [the project scope](https://cli.github.com/manual/gh_project)
for Projects. The account also needs [write access](https://docs.github.com/en/issues/planning-and-tracking-with-projects/managing-your-project/managing-access-to-your-projects)
to each personal or organization project. Organization policies and SSO
can require additional approval. For credentials with no reported OAuth
scopes, check permissions with the issuer. The CLI cannot expand a PAT's
permissions. GitHub CLI uses a credential store where available and may
fall back to its configuration file. Check `gh auth status` for storage details.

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
the matching file during startup or use `setupmjr auth` for options listed in
your installed version’s help. Use standalone authmjr for exact names on
setupmjr 0.12.6. The standalone command removes
obsolete managed GitHub blocks during migration. Windows users can run
the Linux build in WSL.

### Exact token names

Pass a variable name, never a secret value. Use an existing exported variable
or type the secret at the hidden terminal prompt. For example, configure
an Azure application secret and a separate service token with

```sh
authmjr --token AZURE_CLIENT_SECRET
authmjr --token CLOUD_API_KEY --token Team_Secret --non-interactive
```

This saves the value even when supplied through the environment. Skip this
command for temporary credentials injected by a platform.

Each name is case-sensitive and must match `[A-Za-z_][A-Za-z0-9_]*`.
Use only credential variables. Shell control variables such as `PATH` and
`BASH_ENV`, internal loader names, and duplicate names are rejected.
Choose either `--token` or `--suffix`. Using only `--token` skips all default
services and leaves Git configuration alone.

The exact variable takes precedence over its stored file. A missing
credential prompts on a terminal and fails in non-interactive mode.
New shells keep nonempty existing values. Uppercase names use
`~/.config/setupmjr/auth/named-<NAME>.token`. Names with lowercase letters
use `exact-<hexadecimal ASCII name>.token` in that directory so differently
cased names can coexist on case-insensitive filesystems.

`OPENAI_API_KEY`, `ZENODO_TOKEN` and their uppercase suffixed forms reuse
their normal files and loader blocks. Exact `OPENAI_API_KEY` ignores
`OPENAI_KEY`. Use `--openai` to restore alias fallback. For GitHub and
Hugging Face variables with managed aliases, use `--github` or `--hf` and
optionally `--suffix`. Use `--s3` for AWS credentials.

### S3 profiles

S3 uses `~/.aws/credentials` or `AWS_SHARED_CREDENTIALS_FILE`. Supply
`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and optionally `AWS_SESSION_TOKEN`
for unattended writes. Use `AWS_PROFILE=research` to select the example
profile. The default profile is `default`. Rotating a profile without a
session token removes any previous session token.

To read a custom pair of exported variables into a profile, run

```sh
authmjr --s3 --profile research --access-key-env TEAM_ACCESS_ID --secret-key-env TEAM_SECRET
```

Optionally add `--session-token-env TEAM_SESSION`. Both key flags must be
present and all named variables must be distinct and nonempty. These flags
read only those variables, even on a terminal. Omitting the session flag
ignores `AWS_SESSION_TOKEN` and clears any old session token in that profile.
Only the AWS credentials file is updated.

## Go package and development

Import `github.com/MiguelRodo/authmjr` and call
`authmjr.SetupAuth(authmjr.Options{HF: true, Suffix: "TEAM", NonInteractive: true})`.
Handle the returned error before relying on the selected credentials.

Run `go test ./...`, `go vet ./...` and `go build ./cmd/authmjr`.
The release workflow tests main and publishes semantic version tags,
Linux and macOS archives and SHA-256 checksums.
