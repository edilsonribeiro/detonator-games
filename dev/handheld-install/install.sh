#!/bin/sh
# Installs the agent on a Knulli or Batocera handheld on your network, pairs it and starts it with the system.
#   dev/handheld-install/install.sh <handheld address> <https://your.server> [name]
# Asks for the handheld's root password once. Running it again updates the agent and keeps the pairing.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
host=${1:?usage: install.sh <handheld address> <https://your.server> [name]}
server=${2:?usage: install.sh <handheld address> <https://your.server> [name]}
name=${3:-handheld}
agent=${AGENT:-$here/../../agent/target/aarch64-unknown-linux-gnu/release/detonator-agent}
[ -f "$agent" ] || { echo "build the ARM64 agent first: $agent is missing" >&2; exit 1; }
case "$server$name" in *[!A-Za-z0-9:/._-]*) echo "only letters, numbers and : / . _ - in the server and the name" >&2; exit 1 ;; esac

socket=$(mktemp -d)
on() { ssh -o ControlMaster=auto -o ControlPersist=60 -o ControlPath="$socket/s" -o ConnectTimeout=10 "root@$host" "$@"; }
trap 'ssh -o ControlPath="$socket/s" -O exit "root@$host" 2>/dev/null || true; rm -rf "$socket"' EXIT

system=${SYSTEM_DIR:-/userdata/system}
run=${RUN_DIR:-/tmp}
dir=$system/detonator
on "mkdir -p $dir $system/services"
on "cat > $dir/detonator-agent.new && chmod 755 $dir/detonator-agent.new && $dir/detonator-agent.new --version" < "$agent"
on "[ ! -x $system/services/detonator ] || $system/services/detonator stop; mv $dir/detonator-agent.new $dir/detonator-agent"
if on "[ -f $dir/agent.json ]"; then
    echo "Already paired; keeping it."
else
    on "DETONATOR_CONFIG=$dir/agent.json $dir/detonator-agent pair --server $server --name $name"
fi

on "cat > $system/services/detonator && chmod 755 $system/services/detonator" <<EOF
#!/bin/sh
# Sends the running game's memory to a Detonator server. Restarts the agent if it stops.
pidfile=$run/detonator.pid
case "\$1" in
    start)
        [ -f \$pidfile ] && kill -0 "\$(cat \$pidfile)" 2>/dev/null && exit 0
        DETONATOR_CONFIG=$dir/agent.json nohup sh -c '
            trap "kill \\\$child 2>/dev/null; exit 0" TERM
            while :; do $dir/detonator-agent run > $run/detonator.log 2>&1 & child=\$!; wait \$child; sleep 30 & child=\$!; wait \$child; done
        ' > /dev/null 2>&1 < /dev/null &
        echo \$! > \$pidfile ;;
    stop) [ ! -f \$pidfile ] || { kill "\$(cat \$pidfile)" 2>/dev/null; rm -f \$pidfile; } ;;
    status) [ -f \$pidfile ] && kill -0 "\$(cat \$pidfile)" 2>/dev/null && echo started || echo stopped ;;
esac
exit 0
EOF
on "for c in knulli-services batocera-services; do command -v \$c > /dev/null && { \$c enable detonator; exit; }; done; echo 'could not enable the service: turn on DETONATOR in the system settings, under services' >&2"
on "$system/services/detonator start; sleep 5; $system/services/detonator status; cat $run/detonator.log"
on "grep -q 'network_cmd_enable *= *.\\{0,1\\}true' $system/knulli.conf $system/batocera.conf 2>/dev/null" ||
    echo "RetroArch's network commands look off: add global.retroarch.network_cmd_enable=true to $system/knulli.conf (batocera.conf on Batocera)"
echo "Done. Open a game and look at $server"
