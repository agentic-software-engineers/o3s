#!/usr/bin/env bash
#
# NAME
#        job.sh — run one phase of a host job in its fresh container
#
# DESCRIPTION
#        The command of a job's container. It starts the bridge to the host's sockets as the
#        container's own user, then runs as the job's user. It takes the checkout of the approved commit and the
#        job's own files as a tar stream on stdin, carries the proxy and DNS ports to the host's
#        sockets, runs the phase's steps in order in the checkout, and hands the files the host
#        asks for back as a tar stream on stdout. Every step writes to stderr, the job's log. It
#        exits with the code of the first step that fails, and zero once every step succeeds.
#
# FILES
#        o3s/dir      the folder of the checkout the steps run in, relative to src/
#        o3s/env      the job's variables, as NAME=value entries each ended by a NUL
#        o3s/steps    the phase's steps, each ended by a NUL
#        o3s/returns  the paths in the checkout to hand back, each ended by a NUL
#        o3s/ca.crt   the proxy's CA, trusted on top of the system's
#        src/         the checkout of the approved commit

set -euo pipefail

# The folder the job works in, and the user its steps run as
SCRATCH="$1"
JOB_USER="$2"

# Start the bridge as the container's own user, who reaches the host's sockets, and run the rest as the job's user
if [ "$(id -u)" = 0 ]; then
  /opt/o3s/o3s-bridge serve -sockets /run/o3s -proxy 127.0.0.1:3128 -dns 127.0.0.53:53 -transparent 127.0.0.1:3129 >&2 &
  exec setpriv --reuid="$JOB_USER" --regid="$JOB_USER" --init-groups env HOME="/home/$JOB_USER" bash "$0" "$@"
fi

# Keep stdout for the files handed back, and send everything else to the log
exec 3>&1 1>&2

# Work in a scratch folder of the job's own, which goes with the container
mkdir -p "$SCRATCH"
cd "$SCRATCH"

# Take the checkout and the job's own files
tar -x -f -

# Trust the proxy's CA on top of the system's, in the bundle the job's variables name
cat /etc/ssl/certs/ca-certificates.crt o3s/ca.crt > o3s/ca.pem

# Export the job's variables
while IFS= read -r -d '' entry; do
  export "${entry?}"
done < o3s/env

# Wait for the bridge to answer on the proxy port and on the DNS port, the last it opens
for _ in $(seq 100); do
  if (exec 4<>/dev/tcp/127.0.0.1/3128 && exec 5<>/dev/tcp/127.0.0.53/53) 2>/dev/null; then
    break
  fi
  sleep 0.1
done

# Run each step in turn in the job's folder of the checkout, stopping at the first that fails, the stream of the files
# handed back closed to it
WORK_DIR="src/$(cat o3s/dir)"
code=0
while IFS= read -r -d '' step; do
  echo "[o3s] \$ $step"
  (cd "$WORK_DIR" && bash -c "$step") 3>&- || {
    code=$?
    break
  }
done < o3s/steps

# Hand back each asked-for path the checkout holds as it stands, whatever the steps' outcome, a folder without what it
# holds, so the host turns a folder or a link away by its name
while IFS= read -r -d '' path; do
  if [ -e "src/$path" ] || [ -L "src/$path" ]; then
    printf '%s\0' "$path"
  fi
done < o3s/returns | tar -c -f - -C src --no-recursion --null -T - >&3

exit "$code"
