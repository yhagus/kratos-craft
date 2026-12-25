#!/bin/sh
# Runs the API and the web application together for `make dev`. Ctrl+C stops
# both, and when one exits the other is stopped too. The result is a failure
# when the application that exited first failed.
set -u

# Seconds the applications get to shut down before they are killed. Keep it
# above kill_delay in .air.toml, so the server can finish its requests.
grace=15

# POSIX wait cannot return for whichever job ends first, so each one leaves
# its exit status in a file.
results=$(mktemp -d) || exit 1
trap 'rm -rf "$results"' EXIT
processes=

start() {
    (
        make --no-print-directory "dev-$1" </dev/null
        echo $? >"$results/$1"
    ) &
    processes="$processes $!"
}

# Lists those of the given processes that still run, and all processes below
# them. Air gives the server its own process group, so signalling one group
# would miss it.
running() {
    ps -A -o pid= -o ppid= -o stat= | awk -v given="$*" '
        BEGIN { count = split(given, pids, " "); for (i = 1; i <= count; i++) ours[pids[i]] }
        $3 !~ /^Z/ { parent[$1] = $2 }
        END {
            do {
                added = 0
                for (pid in parent)
                    if (!(pid in ours) && (parent[pid] in ours)) { ours[pid]; added = 1 }
            } while (added)
            for (pid in parent) if (pid in ours) printf "%s ", pid
        }'
}

stop() {
    trap '' INT TERM HUP
    processes=$(running $processes)
    [ -z "$processes" ] || kill -TERM $processes 2>/dev/null
    waited=0
    while processes=$(running $processes) && [ -n "$processes" ]; do
        if [ "$waited" -ge "$grace" ]; then
            kill -KILL $processes 2>/dev/null
            break
        fi
        sleep 1
        waited=$((waited + 1))
    done
}

trap 'stop; exit 130' INT
trap 'stop; exit 143' TERM
trap 'stop; exit 129' HUP

start api
start web
while [ ! -s "$results/api" ] && [ ! -s "$results/web" ]; do
    # Remember every process while its parent lives: once a parent exits,
    # nothing connects what it leaves behind with this script. Ctrl+C can
    # interrupt the listing itself; an empty one says nothing then.
    seen=$(running $processes)
    [ -z "$seen" ] || processes=$seen
    sleep 1
done

status=0
for name in api web; do
    [ -s "$results/$name" ] || continue
    read -r code <"$results/$name"
    echo "make dev: dev-$name exited with status $code, stopping both" >&2
    [ "$code" -eq 0 ] || status=$code
done
stop
exit "$status"
