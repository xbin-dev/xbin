#!/bin/sh
# hack/docker-hostnet.sh — the container engine in $XBIN_DOCKER (else
# docker) with every `build` run on the host's network; hack/prepush.sh hands
# it to its docker steps as DOCKER (the build scripts call "$DOCKER" build).
# A build step on docker's default bridge adds an interface to the host, and
# every Chromium running on the machine then fails its in-flight loads
# (ERR_NETWORK_CHANGED; hack/check-sh.sh runs shellcheck's container with
# --network none for the same reason) — the UI harness and the agent
# template's scripts run beside the docker steps. Everything else is passed
# to the engine as it is.
engine=${XBIN_DOCKER:-docker}
if [ "${1:-}" = build ]; then
  shift
  exec "$engine" build --network host "$@"
fi
exec "$engine" "$@"
