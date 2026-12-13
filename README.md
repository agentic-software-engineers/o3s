<p align="center">
  <picture>
    <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/ase/badge/banner-mobile-dark.svg">
    <source media="(max-width: 600px)" srcset="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/ase/badge/banner-mobile-light.svg">
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/ase/badge/banner-dark.svg">
    <img src="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/ase/badge/banner-light.svg" alt="Built by agents, harnessed by Agentic Software Engineers" width="100%">
  </picture>
</p>

<p align="center">
  <img src="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/o3s/logo/mark/color.svg" alt="o3s logo" width="170">
</p>

<h1 align="center">o3s</h1>

<p align="center">
  <b>Everything ready. Everything parallel. Everything locked down.</b>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/architecture-dark.excalidraw.svg">
    <img src=".github/assets/architecture.excalidraw.svg" alt="Agents work side by side in the cage alongside predefined and self-built features; every connection they open goes through o3s on the host, which holds the allowlist and the secrets, and is either allowed out to the internet or denied" width="100%">
  </picture>
</p>

<p align="center">
  <img src="https://cdn.simpleicons.org/googlechrome" alt="Chrome Headless Shell" title="Chrome Headless Shell" height="48">
  <img src="https://cdn.simpleicons.org/claude" alt="Claude Code" title="Claude Code" height="48">
  <img src="https://cdn.simpleicons.org/docker" alt="Docker (DinD)" title="Docker (DinD)" height="48">
  <img src="https://cdn.simpleicons.org/gitea" alt="Gitea CLI (tea)" title="Gitea CLI (tea)" height="48">
  <img src="https://cdn.simpleicons.org/github" alt="GitHub CLI (gh)" title="GitHub CLI (gh)" height="48">
  <img src="https://cdn.simpleicons.org/gitlab" alt="GitLab CLI (glab)" title="GitLab CLI (glab)" height="48">
  <img src="https://cdn.simpleicons.org/go" alt="Go" title="Go" height="48">
  <img src="https://cdn.simpleicons.org/kubernetes" alt="Kubernetes (KinD)" title="Kubernetes (KinD)" height="48">
  <img src="https://cdn.simpleicons.org/latex" alt="LaTeX" title="LaTeX" height="48">
  <img src="https://cdn.simpleicons.org/nodedotjs" alt="Node" title="Node" height="48">
  <img src="https://cdn.simpleicons.org/opencode" alt="OpenCode" title="OpenCode" height="48">
  <img src="https://cdn.simpleicons.org/python" alt="Python" title="Python" height="48">
  <img src="https://cdn.simpleicons.org/rust" alt="Rust" title="Rust" height="48">
</p>

If you are not willing to trade security for productivity, o3s is a match. Let an agent generate every line of code, and review every line by hand or none at all. Either way, the features that shape your agents' environment, the hosts they reach and the secrets they can read stay yours to decide.

[Anthropic][ref] and [OpenAI][cdx] both ship a reference devcontainer, deliberately minimal: Anthropic's applies a short hardcoded allowlist from inside the container, and OpenAI's tells you to add your own DNS filtering. o3s starts where they stop: productivity on steroids, and deterministic enforcement (harness) to get there.

We created o3s to keep pace: trusted environments, several projects at once, and several features inside each. AI will not be the death of good engineering. It is the golden era of agentic software engineers. This is how we build with it and still stand behind every line that ships.

## Commands

Run `o3s` alone for a menu that leads through each of them.

**firewall**
```sh
# Allows the hosts the cage may reach, for good or for a set time
o3s firewall add github.com --port 22 --port 443 --for 1h
```

**secret**
```sh
# Lets the cage use a secret while its value stays on the host
echo "$EXAMPLE_TOKEN" | o3s secret add EXAMPLE_TOKEN
```

**feature store**
```sh
# Selects where the cage's tools come from, curated, reproducible and locked down
o3s feature store add ghcr.io/agentic-software-engineers/devcontainer-features
```

**feature**
```sh
# Installs a tool properly, pinned and wired to its hosts, env and config
o3s feature add ghcr.io/agentic-software-engineers/devcontainer-features/claude-code
```

**project**
```sh
# Clones a repository into ~/projects in the cage and adds it to the workspace
o3s project add torvalds/linux
```

**cage**
```sh
# Opens a shell in the home's cage
o3s cage shell

# Collects the home's logs and the engine's view of its cage into a folder, as they stand
o3s cage logs
```

**update**
```sh
# Brings the binary, its images, the stack and your features forward
o3s update
```

**home**
```sh
# Makes a second home under a name of its own, works on it from any folder, and lists every home
o3s init --name dev
o3s --home dev cage shell
o3s home ls
```

## Getting started

**Prerequisites:** Linux or macOS on amd64 or arm64, QEMU on Linux, which runs the VM through [Lima](https://lima-vm.io) the installer brings along, [VS Code](https://code.visualstudio.com/download) with the [Dev Containers extension](https://marketplace.visualstudio.com/items?itemName=ms-vscode-remote.remote-containers), and tar and xz. A home without its VM runs on [Docker](https://docs.docker.com/engine/install/) with Compose, and its host process under the user's service manager, systemd on Linux and launchd on macOS.

1. Install o3s.
   ```sh
   curl -fsSL https://github.com/agentic-software-engineers/o3s/releases/latest/download/install.sh | sh
   ```
2. Create your home.
   ```sh
   o3s init
   ```
3. Open its cage.
   ```sh
   o3s cage shell
   ```
   It also opens in VS Code through the [Remote - SSH extension](https://marketplace.visualstudio.com/items?itemName=ms-vscode-remote.remote-ssh) for a home in its VM. VS Code fetches its server on your machine whenever the VM reaches no download host, and copies it in, so the VM and the cage need no way out to fetch it.
   ```sh
   o3s cage ide
   ```

> [!WARNING]
> Only `~/features`, `~/o3s`, and `~/projects` survive a rebuild in the cage. Keep your work in `~/projects`, where `o3s project add` puts it.

## What you get

### Security

Your security model lives in one file, which hosts the cage reaches and which secrets it uses. Their values stay on the host, and the proxy injects them on the way out.

```jsonc
{
  "$schema": "./.devcontainer/o3s.schema.json",
  "hosts": [
    // yours
    { "name": "github.com", "ports": [22, 443], "neededBy": { "run": ["user"] } },

    // o3s
    { "name": "ghcr.io", "ports": [443], "neededBy": { "build": ["o3s"] } },
    { "name": "pkg-containers.githubusercontent.com", "ports": [443], "neededBy": { "build": ["o3s"] } },

    // claude-code
    { "name": "api.anthropic.com", "ports": [443], "secret": "ANTHROPIC_API_KEY", "inject": ["header"], "neededBy": { "run": ["ghcr.io/agentic-software-engineers/devcontainer-features/claude-code"] } },
    { "name": "platform.claude.com", "ports": [443], "neededBy": { "run": ["ghcr.io/agentic-software-engineers/devcontainer-features/claude-code"] } },

    // dind
    { "name": "*.docker.io", "ports": [443], "neededBy": { "run": ["ghcr.io/agentic-software-engineers/devcontainer-features/dind"] } },
    { "name": "production.cloudfront.docker.com", "ports": [443], "neededBy": { "run": ["ghcr.io/agentic-software-engineers/devcontainer-features/dind"] } },

    // go
    { "name": "proxy.golang.org", "ports": [443], "neededBy": { "run": ["ghcr.io/agentic-software-engineers/devcontainer-features/go"] } },
    { "name": "sum.golang.org", "ports": [443], "neededBy": { "run": ["ghcr.io/agentic-software-engineers/devcontainer-features/go"] } },

    // rust
    { "name": "index.crates.io", "ports": [443], "neededBy": { "run": ["ghcr.io/agentic-software-engineers/devcontainer-features/rust"] } },
    { "name": "static.crates.io", "ports": [443], "neededBy": { "run": ["ghcr.io/agentic-software-engineers/devcontainer-features/rust"] } },
    { "name": "static.rust-lang.org", "ports": [443], "neededBy": { "run": ["ghcr.io/agentic-software-engineers/devcontainer-features/rust"] } }
  ],
  "stores": [
    { "id": "ghcr.io/devcontainers/features" },
    { "id": "ghcr.io/agentic-software-engineers/devcontainer-features" }
  ]
}
```

See the [configuration](https://agentic-software-engineers.com/docs/o3s/configuration) for every setting it takes.

### Productivity

Several agents work side by side, each on its own branch or worktree. Everything lands in one view for you to review.

```json
{
  "folders": [
    { "name": "o3s", "path": "/home/ubuntu/o3s" },
    { "name": "eval-harness", "path": "/home/ubuntu/projects/eval-harness" },
    { "name": "inference-engine", "path": "/home/ubuntu/projects/inference-engine" },
    { "name": "inference-engine.worktrees", "path": "/home/ubuntu/projects/inference-engine.worktrees" },
    { "name": "triton-kernels", "path": "/home/ubuntu/projects/triton-kernels" },
    { "name": "triton-kernels.worktrees", "path": "/home/ubuntu/projects/triton-kernels.worktrees" },
    { "name": "wafer-scale-compiler", "path": "/home/ubuntu/projects/wafer-scale-compiler" }
  ]
}
```

### Velocity

Fail fast, fix faster, ship fastest. Your agents see every repository at once, the best context they can get. With Docker, Compose and Kubernetes inside the cage they run your whole stack there, break it and bring it back without touching anything real.

```json
{
  "features": {
    "ghcr.io/agentic-software-engineers/devcontainer-features/claude-code:3": {
      "stateDir": "/home/ubuntu/features/ghcr.io/agentic-software-engineers/devcontainer-features/claude-code"
    },
    "ghcr.io/agentic-software-engineers/devcontainer-features/dind:7": {
      "stateDir": "/home/ubuntu/features/ghcr.io/agentic-software-engineers/devcontainer-features/dind"
    },
    "ghcr.io/agentic-software-engineers/devcontainer-features/go:2": {
      "stateDir": "/home/ubuntu/features/ghcr.io/agentic-software-engineers/devcontainer-features/go"
    },
    "ghcr.io/agentic-software-engineers/devcontainer-features/rust:2": {
      "stateDir": "/home/ubuntu/features/ghcr.io/agentic-software-engineers/devcontainer-features/rust"
    }
  }
}
```

## References

> [!TIP]
> Is o3s worth your limited time? Decide on your security model:
>
> **My agent is actively malicious and tries to escape**\
> ❌ No, a VM boundary is stronger than containers.
>
> **My long-leash-but-not-weaponized agent needs deterministic boundaries**\
> ✅ Yes, the architecture delivers security coupled with convenience.

See the [comparison](https://agentic-software-engineers.com/docs/o3s/comparison) for others working on the same problem.

Something here you would do differently? Open an issue, send a pull request, or just get in touch. And if one of the others fits you better, take it, as long as you keep both your security and your productivity. You are always welcome back.

## What the name means

<table align="center" width="80%">
  <tr>
    <td width="50%" valign="top" align="center">
      <img src="https://img.shields.io/badge/Open-29b6ee?style=for-the-badge" alt="Open">
      <p>Read every line, shape it however you like, and make the whole setup truly your own to trust and extend.</p>
    </td>
    <td width="50%" valign="top" align="center">
      <img src="https://img.shields.io/badge/Secure-29b6ee?style=for-the-badge" alt="Secure">
      <p>Give AI agents and untrusted code a long leash while you control the network they reach and the secrets they read.</p>
    </td>
  </tr>
</table>

<table align="center" width="80%">
  <tr>
    <td width="50%" valign="top" align="center">
      <img src="https://img.shields.io/badge/Software-29b6ee?style=for-the-badge" alt="Software">
      <p>Built for engineers and their agents to take your whole stack from prototype to production with minimal friction.</p>
    </td>
    <td width="50%" valign="top" align="center">
      <img src="https://img.shields.io/badge/Suite-29b6ee?style=for-the-badge" alt="Suite">
      <p>Agents, containers, languages, and all your projects, wired together into one platform you just open and use.</p>
    </td>
  </tr>
</table>

<p align="center">
  open secure software suite, or osss, shortened to o3s.
</p>

[ref]: https://github.com/anthropics/claude-code/tree/d945a61bc6346abce607252d5667df8a3bf0461a/.devcontainer
[cdx]: https://github.com/openai/codex/tree/900b1e4cec1c4eada106a8071fc89c11c50de9a6/.devcontainer
