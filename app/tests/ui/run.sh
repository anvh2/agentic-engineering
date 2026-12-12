#!/bin/bash
# Runs the desktop acceptance scenarios against the real application with
# scripted agents. Usage: tests/ui/run.sh <new-empty-work-dir> [scenario.mjs...]
# Needs: wails, node 22, Google Chrome, git, go, and AE_KNOWLEDGE_ROOT.
# Nothing here touches app/build or any process it did not start: the app is
# copied into the work directory, built there with -tags agentmock, given its
# own data directory and its own dev-server port (AE_UI_PORT, default 34120).
set -eu
APP=$(cd "$(dirname "$0")/../.." && pwd)
W=${1:?work directory}; shift || true
PORT=${AE_UI_PORT:-34120}
K=${AE_KNOWLEDGE_ROOT:?set AE_KNOWLEDGE_ROOT to an engineering-knowledge checkout}
[ -z "$(ls -A "$W" 2>/dev/null)" ] || { echo "work directory $W must be empty" >&2; exit 2; }
if lsof -nP -iTCP:"$PORT" -sTCP:LISTEN >/dev/null 2>&1; then echo "port $PORT is in use; set AE_UI_PORT" >&2; exit 2; fi
mkdir -p "$W/data" "$W/shots" "$W/repos" "$W/app"
rsync -a --exclude vendor --exclude node_modules --exclude build/bin --exclude .git "$APP/" "$W/app/"
ln -s "$APP/frontend/node_modules" "$W/app/frontend/node_modules"
for repo in backend frontend; do
  mkdir -p "$W/repos/$repo"; (cd "$W/repos/$repo" && git init -q && printf '.worktrees/\n' > .gitignore)
done
(cd "$W/repos/backend" && printf 'module example.com/m1-test-backend\n\ngo 1.22\n' > go.mod \
  && printf 'package backend\n\nimport "net/http"\n\n// NewMux serves the service endpoints.\nfunc NewMux() *http.ServeMux { return http.NewServeMux() }\n' > server.go \
  && git add -A && git -c user.name=T -c user.email=t@l commit -qm baseline)
(cd "$W/repos/frontend" && printf 'export function render() { return ""; }\n' > status.mjs && git add -A && git -c user.name=T -c user.email=t@l commit -qm baseline)

start_app() {
  # The cd is a separate command so that $! is wails itself, which stop_app signals.
  (cd "$W/app" || exit 1; AE_DATA_DIR="$W/data" AE_MOCK_STEPS="${AE_MOCK_STEPS:-8}" AE_MOCK_PACE_MS="${AE_MOCK_PACE_MS:-400}" \
  wails dev -nosyncgomod -tags agentmock -devserver "localhost:$PORT" -loglevel Info >> "$W/wails.log" 2>&1 & echo $! > "$W/wails.pid")
  n=0; until curl -fs "http://localhost:$PORT" >/dev/null 2>&1; do n=$((n+1)); [ $n -lt 240 ] || { echo "app did not start; see $W/wails.log" >&2; exit 1; }; sleep 2; done
}
stop_app() {
  pid=$(cat "$W/wails.pid" 2>/dev/null || true)
  [ -n "$pid" ] && kill -INT "$pid" 2>/dev/null || true
  sleep 4
  # Only a process running from this work directory's own build may be stopped.
  for p in $(lsof -nP -iTCP:"$PORT" -sTCP:LISTEN -t 2>/dev/null); do
    case "$(ps -o command= -p "$p")" in "$W"/app/build/bin/*) kill "$p" 2>/dev/null || true;; esac
  done
}
trap stop_app EXIT
start_app
echo "app is up on :$PORT (work dir $W)"
cd "$APP/tests/ui"
REPOS="$W/repos" KNOWLEDGE="$K" node cdp.mjs "http://localhost:$PORT" seed.mjs
# Select the project, then run the scenarios.
scenarios=("$@"); [ ${#scenarios[@]} -gt 0 ] || scenarios=(ui-e2e.mjs walk.mjs)
# A failed scenario does not stop the later ones, but the run reports it.
failed=0
for scenario in "${scenarios[@]}"; do
  # --restart closes the application and starts it again over the same data.
  if [ "$scenario" = --restart ]; then echo "== restart"; stop_app; start_app; continue; fi
  # --crash kills the application without letting it settle, then starts it again.
  if [ "$scenario" = --crash ]; then
    echo "== crash"
    for p in $(lsof -nP -iTCP:"$PORT" -sTCP:LISTEN -t 2>/dev/null); do
      case "$(ps -o command= -p "$p")" in "$W"/app/build/bin/*) kill -9 "$p";; esac
    done
    stop_app; start_app; continue
  fi
  echo "== $scenario"; DIR="$W/shots" W="$W" node cdp.mjs "http://localhost:$PORT" "$scenario" || failed=1
done
exit $failed
