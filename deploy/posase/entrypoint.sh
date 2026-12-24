#!/bin/sh
set -u
if [ "$1" != https ]; then
    exec /distributor "$@"
fi
# The Docker restart policy restarts the pair if either service exits.
agent=
proxy=
stop() {
    trap '' TERM INT
    if [ -n "$proxy" ]; then kill -TERM "$proxy" 2>/dev/null || :; fi
    if [ -n "$agent" ]; then kill -TERM "$agent" 2>/dev/null || :; fi
    wait
}
trap 'stop; exit 0' TERM INT
/distributor agent --config /config/agent.yaml &
agent=$!
caddy run --config /etc/caddy/Caddyfile --adapter caddyfile &
proxy=$!
wait -n
status=$?
stop
exit "$status"
