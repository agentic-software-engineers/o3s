# The probe the VM suite builds and runs inside the cage, on the cage image the suite has already loaded there
FROM ghcr.io/agentic-software-engineers/o3s-cage:latest

# A build step reaches a listed host through the proxy, free of proxy settings
RUN curl -sS -o /dev/null https://ghcr.io/v2/
