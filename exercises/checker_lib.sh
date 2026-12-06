#!/usr/bin/env bash

# --- Colorized Logging & Error Handling ---
# Provides standardized, colored output for script execution.

# Color constants
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# --- Machine-Readable Events ---
# When dockerlings runs a check it sets DOCKERLINGS_EVENTS to a file path, and
# every log_* call below also appends one JSON line there, e.g.
#   {"type":"fail","message":"Container 'web' is not running.","hint":"..."}
# Types: info, pass, fail. The colored terminal output stays the same, so a
# check run by hand (`bash check.sh`) behaves exactly as before.

# Usage: _json_string "text"  ->  prints "text" as a JSON string literal
_json_string() {
  # Drop control characters JSON cannot hold raw (keep \t \n \r, escaped below).
  local s bs="\\" q='"'
  # LC_ALL=C: BSD tr (macOS) rejects invalid UTF-8 in other locales.
  s=$(printf '%s' "$1" | LC_ALL=C tr -d '\000-\010\013\014\016-\037')
  # Replacements are quoted: bash 5.2 treats an unquoted & or \ in them specially.
  s=${s//"$bs"/"$bs$bs"}
  s=${s//"$q"/"$bs$q"}
  s=${s//$'\t'/"${bs}t"}
  s=${s//$'\n'/"${bs}n"}
  s=${s//$'\r'/"${bs}r"}
  printf '"%s"' "$s"
}

# Usage: _emit_event "type" "message" ["hint"]
_emit_event() {
  [ -n "${DOCKERLINGS_EVENTS:-}" ] || return 0
  {
    printf '{"type":"%s","message":' "$1"
    _json_string "$2"
    if [ -n "${3:-}" ]; then
      printf ',"hint":'
      _json_string "$3"
    fi
    printf '}\n'
  } >>"$DOCKERLINGS_EVENTS"
}

# Usage: log_success "Message"
log_success() {
  echo -e "${GREEN}✅ Success: $1${NC}"
  _emit_event pass "$1"
}

# Usage: log_fail "Message" ["Hint"]
log_fail() {
  echo -e "${RED}❌ Failed: $1${NC}"
  if [ -n "${2:-}" ]; then
    echo "Hint: $2"
  fi
  _emit_event fail "$1" "${2:-}"
  exit 1
}

# Usage: log_info "Message"
log_info() {
  echo -e "${YELLOW}--> $1${NC}"
  _emit_event info "$1"
}

# Usage: log_cleanup "Message"
# The first line of every cleanup trap. A check can outlive the dockerlings
# process that reads its output (the TUI quit, the terminal closed): every
# write then goes to a closed pipe, and SIGPIPE would end bash before anything
# is removed. So ignore SIGPIPE, and let the message fail quietly. It is not
# an event either: cleanup runs after every check, so it is never the step
# that failed.
log_cleanup() {
  trap '' PIPE
  DOCKERLINGS_EVENTS='' log_info "$1" || true
}

# --- Prerequisite Checks ---

# Usage: require_file "Dockerfile"
require_file() {
  if [ ! -f "$1" ]; then
    log_fail "'$1' not found in this directory."
  fi
}

# Usage: require_compose
# Some Linux installs ship Docker without the Compose v2 plugin. Say so,
# instead of letting `docker compose up` fail and blaming the YAML.
require_compose() {
  if ! docker compose version >/dev/null 2>&1; then
    log_fail "Docker Compose v2 is not installed ('docker compose' does not work)." "Install the 'docker-compose-plugin' package, or Docker Desktop, then try again."
  fi
}

# --- Docker Interaction Functions ---

# Usage: build_image "image_name"
build_image() {
  log_info "Building image '$1' from Dockerfile..."
  if ! docker build -t "$1" .; then
    log_fail "Docker image build failed." "Check the syntax of your Dockerfile."
  fi
  log_info "Image built successfully."
}

# Usage: assert_container_running "container_name"
assert_container_running() {
  log_info "Checking for running container '$1'..."
  if ! docker ps --filter "name=^$1$" --filter "status=running" | grep "$1" >/dev/null; then
    log_fail "Container '$1' is not running." "Did you use the correct '--name' flag in your 'docker run' or 'container_name' in your compose file?"
  fi
  log_info "Container '$1' is running."
}

# Usage: check_web_endpoint "host_port" "expected_text" ["container_name_for_logs"]
check_web_endpoint() {
  local port="$1"
  local expected_text="$2"
  local container_for_logs="${3:-}"
  local url="http://localhost:$port"

  log_info "Waiting for application..."
  sleep 3 # A simple static wait

  if [ -n "$container_for_logs" ] && ! docker ps --filter "name=^$container_for_logs$" --filter "status=running" | grep "$container_for_logs" >/dev/null; then
    docker logs "$container_for_logs"
    log_fail "Container '$container_for_logs' exited prematurely." "Check for runtime errors, e.g., missing dependencies in minimal base image."
  fi
  log_info "Checking response from $url..."
  if curl -s --fail "$url" | grep "$expected_text" >/dev/null; then
    log_success "Application responded correctly."
  else
    if [ -n "$container_for_logs" ]; then
      echo "Container logs for '$container_for_logs':"
      docker logs "$container_for_logs"
    fi
    log_fail "Application did not respond as expected." "Check your application's logs and ensure it's running correctly."
  fi
}

# --- Generic Cleanup ---
# Scripts can add resource names to these arrays for automatic cleanup on exit.
# Each starts with one empty entry on purpose: macOS ships bash 3.2, where
# expanding an empty array under `set -u` is an "unbound variable" error.

declare -a CONTAINERS_TO_CLEAN=("${CONTAINERS_TO_CLEAN[@]:-}")
declare -a IMAGES_TO_CLEAN=("${IMAGES_TO_CLEAN[@]:-}")
declare -a NETWORKS_TO_CLEAN=("${NETWORKS_TO_CLEAN[@]:-}")

cleanup() {
  log_cleanup "Cleaning up resources..."
  for container in "${CONTAINERS_TO_CLEAN[@]}"; do
    # -f kills at once: docker stop waits 10s for a process that ignores
    # SIGTERM (busybox sleep does). -v removes the container's anonymous
    # volumes (postgres declares one), which would otherwise pile up after
    # every check; named volumes stay.
    docker rm -fv "$container" >/dev/null 2>&1 || true
  done
  for image in "${IMAGES_TO_CLEAN[@]}"; do
    docker rmi "$image" >/dev/null 2>&1 || true
  done
  for network in "${NETWORKS_TO_CLEAN[@]}"; do
    docker network rm "$network" >/dev/null 2>&1 || true
  done
}
trap cleanup EXIT
