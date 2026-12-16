#!/bin/sh
# Manual test environment: the current working tree built into a binary, a
# scratch database, and a local server for the e2e fixture feeds. Processes are
# detached with setsid so they outlive the shell (and any agent harness) that
# started them; stop them with `stop`.

set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
state="$root/tmp/dev-env"
password="fusion"

usage() {
  cat <<'EOF'
Usage: ./scripts.sh dev-env <command>

Commands:
  start [--lan] [--no-build]
            Build the working tree and (re)start the environment, keeping its
            data. Listens on localhost; --lan also listens on the LAN IP.
  stop      Stop the environment and keep its data
  reset     Stop the environment and delete its data
EOF
}

port_free() {
  python3 -c 'import socket, sys; socket.socket().bind(("", int(sys.argv[1])))' "$1" 2>/dev/null
}

free_port() {
  python3 -c 'import socket; s = socket.socket(); s.bind(("", 0)); print(s.getsockname()[1])'
}

# Reuse the last port when possible so URLs survive a restart.
pick_port() {
  file="$state/$1.port"
  if [ -f "$file" ] && port_free "$(cat "$file")"; then
    cat "$file"
  else
    free_port | tee "$file"
  fi
}

lan_ip() {
  ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p'
}

stop_env() {
  for name in fusion feeds; do
    pid_file="$state/$name.pid"
    [ -f "$pid_file" ] || continue
    pid=$(cat "$pid_file")
    if kill "$pid" 2>/dev/null; then
      i=0
      while kill -0 "$pid" 2>/dev/null && [ $i -lt 50 ]; do
        sleep 0.1
        i=$((i + 1))
      done
    fi
    rm -f "$pid_file"
  done
}

wait_ready() {
  i=0
  until curl -fs -o /dev/null "$1"; do
    i=$((i + 1))
    if [ $i -ge 100 ]; then
      echo "fusion did not become ready; see $state/fusion.log" >&2
      exit 1
    fi
    sleep 0.2
  done
}

seed() {
  base=$1
  feeds_port=$2
  jar="$state/cookies"
  curl -fsS -c "$jar" -o /dev/null -H 'content-type: application/json' \
    -d "{\"password\":\"$password\"}" "$base/api/sessions"
  for fixture in rss atom ordered; do
    curl -fsS -b "$jar" -o /dev/null -H 'content-type: application/json' \
      -d "{\"group_id\":1,\"name\":\"Fixture $fixture\",\"link\":\"http://127.0.0.1:$feeds_port/$fixture.xml\"}" \
      "$base/api/feeds"
  done
  rm -f "$jar"
}

start_env() {
  lan=false
  build=true
  for arg in "$@"; do
    case "$arg" in
    --lan) lan=true ;;
    --no-build) build=false ;;
    *)
      usage
      exit 1
      ;;
    esac
  done

  if $lan; then
    ip=$(lan_ip)
    if [ -z "$ip" ]; then
      echo "could not detect a LAN IP" >&2
      exit 1
    fi
    host="0.0.0.0"
  else
    host="127.0.0.1"
  fi

  mkdir -p "$state"
  stop_env

  if $build || [ ! -x "$state/fusion" ]; then
    (cd "$root" && ./scripts.sh build-frontend && ./scripts.sh build-backend)
    # Run a copy so e2e runs that rebuild build/fusion leave this one alone.
    cp "$root/build/fusion" "$state/fusion"
  fi

  fusion_port=$(pick_port fusion)
  feeds_port=$(pick_port feeds)
  fresh=false
  [ -f "$state/fusion.db" ] || fresh=true

  setsid python3 -m http.server "$feeds_port" --bind 127.0.0.1 \
    --directory "$root/frontend/e2e/fixtures/feeds" >"$state/feeds.log" 2>&1 </dev/null &
  echo $! >"$state/feeds.pid"

  (
    # Inherited settings (OIDC, rate limits, pull tuning) would change what
    # the tester sees, so only the values below apply.
    for var in $(env | sed -n 's/^\(FUSION_[A-Z_]*\)=.*/\1/p'); do
      unset "$var"
    done
    cd "$state"
    FUSION_HOST="$host" \
      FUSION_PORT="$fusion_port" \
      FUSION_DB_PATH="$state/fusion.db" \
      FUSION_PASSWORD="$password" \
      FUSION_ALLOW_PRIVATE_FEEDS=true \
      setsid ./fusion >"$state/fusion.log" 2>&1 </dev/null &
    echo $! >"$state/fusion.pid"
  )

  wait_ready "http://127.0.0.1:$fusion_port/"
  if $fresh; then
    seed "http://127.0.0.1:$fusion_port" "$feeds_port"
  fi

  echo "fusion is running (data and logs in $state)"
  echo "  url:      http://127.0.0.1:$fusion_port"
  if $lan; then
    echo "  lan url:  http://$ip:$fusion_port"
  fi
  echo "  password: $password"
  echo "  stop:     ./scripts.sh dev-env stop"
}

case "${1:-}" in
start)
  shift
  start_env "$@"
  ;;
stop)
  stop_env
  ;;
reset)
  stop_env
  rm -rf "$state"
  ;;
*)
  usage
  exit 1
  ;;
esac
