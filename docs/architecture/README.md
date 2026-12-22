# Architecture

The pictures and the LikeC4 exports in `likec4/` are drawn from `model.yaml` and `views/` with `npm ci && npm run draw` in this folder, and CI fails when the committed files differ from what they draw.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/context.dark.svg">
  <img src="pictures/context.light.svg" alt="o3s among the developer, VS Code and the hosts a home allows">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/container.dark.svg">
  <img src="pictures/container.light.svg" alt="The o3s command, the host process, the cage, the gate and o3s-forward">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/process.dark.svg">
  <img src="pictures/process.light.svg" alt="A process home on the host's Docker, the cage under Sysbox and the gate under runc">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/vm.dark.svg">
  <img src="pictures/vm.light.svg" alt="A VM home, its Docker inside a VM reached over vsock alone">
</picture>
