#!/usr/bin/env bash
#
# NAME
#        redirect.sh — lead the way out of the containers inside the cage through its bridge
#
# DESCRIPTION
#        Redirects the DNS queries of the containers of the engine inside, whether they ask
#        the cage or a server beyond it, to o3s-bridge's DNS port for them, and every TCP
#        connection they open beyond the cage to its port for redirected connections, which
#        tunnels each one through the host's proxy to the host it names. Packets between those
#        containers, and to the ports the engine publishes on the cage, keep their way.
#
# SEE ALSO
#        start.sh, cmd/o3s-bridge

set -euo pipefail

# The bridge's ports for the redirected DNS queries and connections
DNS_PORT=1053
TRANSPARENT_PORT=3129

# The private and link-local ranges the networks inside the cage draw their addresses from
INSIDE=10.0.0.0/8,100.64.0.0/10,169.254.0.0/16,172.16.0.0/12,192.168.0.0/16

# One chain holds the redirect, so each start writes it afresh
iptables -w -t nat -N O3S 2>/dev/null || iptables -w -t nat -F O3S
# Queries to the cage's own addresses reach the bridge, and every other packet for the cage keeps its way
iptables -w -t nat -A O3S -m addrtype --dst-type LOCAL -p udp --dport 53 -j REDIRECT --to-ports "$DNS_PORT"
iptables -w -t nat -A O3S -m addrtype --dst-type LOCAL -p tcp --dport 53 -j REDIRECT --to-ports "$DNS_PORT"
iptables -w -t nat -A O3S -m addrtype --dst-type LOCAL -j RETURN
# Packets between the networks inside keep their way
iptables -w -t nat -A O3S -d "$INSIDE" -j RETURN
# Queries and connections beyond the cage reach the bridge
iptables -w -t nat -A O3S -p udp --dport 53 -j REDIRECT --to-ports "$DNS_PORT"
iptables -w -t nat -A O3S -p tcp --dport 53 -j REDIRECT --to-ports "$DNS_PORT"
iptables -w -t nat -A O3S -p tcp -j REDIRECT --to-ports "$TRANSPARENT_PORT"

# Send every packet that arrives from the networks inside through the chain
RULE=(! -i lo -j O3S)
iptables -w -t nat -C PREROUTING "${RULE[@]}" 2>/dev/null || iptables -w -t nat -I PREROUTING 1 "${RULE[@]}"
