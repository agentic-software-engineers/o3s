# Architecture

The pictures and the LikeC4 exports in `likec4/` are drawn from `model.yaml` and `views/` with `npm ci && npm run draw` in this folder, and CI fails when the committed files differ from what they draw.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/context.dark.svg">
  <img src="pictures/context.light.svg" alt="o3s among the developer, VS Code and the hosts a home allows">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/container.dark.svg">
  <img src="pictures/container.light.svg" alt="The o3s command, the host process, the cage and o3s-forward">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/process.dark.svg">
  <img src="pictures/process.light.svg" alt="A process home on the host's Docker, the cage under Sysbox or runc">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/cloud-hypervisor.dark.svg">
  <img src="pictures/cloud-hypervisor.light.svg" alt="A VM home on Linux, its VM in a cloud-hypervisor process reached over vsock">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/vz.dark.svg">
  <img src="pictures/vz.light.svg" alt="A VM home on macOS, its VM in an o3s process reached over vsock">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="pictures/hcs.dark.svg">
  <img src="pictures/hcs.light.svg" alt="A VM home on Windows, its VM a compute system reached over Hyper-V sockets">
</picture>
