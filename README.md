<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/brand/ase/badge/dark.png">
    <img src="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/brand/ase/badge/light.png" alt="Built by agents, harnessed by Agentic Software Engineers" width="100%">
  </picture>
</p>

<p align="center">
  <img src="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/projects/o3s/logo/mark/color.svg" alt="o3s logo" width="170">
</p>

<h1 align="center">o3s</h1>

<p align="center">
  <b>Open the projects. Run the agents. Stay locked down.</b>
</p>

<p align="center">
  <a href="https://agentic-software-engineers.com/terminal/o3s">Try the demo in the browser</a> · <a href="https://agentic-software-engineers.com/docs/o3s">Get started</a>
</p>

<p align="center">
  <a href="https://github.com/agentic-software-engineers/o3s/actions/workflows/test.yaml"><img src="https://github.com/agentic-software-engineers/o3s/actions/workflows/test.yaml/badge.svg?branch=main&event=push" alt="check"></a>
  <a href="https://github.com/agentic-software-engineers/o3s/releases/latest"><img src="https://img.shields.io/github/v/release/agentic-software-engineers/o3s?logo=github&labelColor=24292e" alt="release"></a>
  <a href="https://github.com/agentic-software-engineers/o3s/blob/main/LICENSE"><img src="https://img.shields.io/github/license/agentic-software-engineers/o3s?logo=github&labelColor=24292e" alt="license"></a>
</p>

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
o3s project add https://github.com/torvalds/linux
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
o3s list

# Keeps the home in a folder a private git repository can hold, and makes it again on another machine
o3s save my-home
o3s init --from my-home

# Starts the home at boot on a Linux server, before anyone logs in
o3s autostart enable
```

## What you get

### Security

Your security model lives in one file, which hosts the cage reaches and which secrets it uses. Their values stay on the host, and the proxy injects them on the way out.

A cage forwards no ports, so an agent CLI signs in there with its device or paste-code flow, such as `codex login --device-auth`, the paste-code flow of Claude Code's `/login`, or the device flow mistral-vibe picks in a dev container.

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
