#!/usr/bin/env bash
# Ervisio Repo Docker setup: writes .env, config/config.toml and the master
# key, then starts the stack. Safe to re-run: existing secrets are kept.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"

non_interactive=0
admin_email=""
url=""
ervisio=""
runner=""
updater=""

usage() {
  cat <<USAGE
Usage: ./setup.sh [--non-interactive] [--admin-email EMAIL] [--url PUBLIC_URL] [--ervisio yes|no] [--runner yes|no] [--updater yes|no]

  --non-interactive   never prompt; use flags and defaults
  --admin-email       contact address, shown in the next steps
  --url               public URL of the instance (default http://localhost:3400)
  --ervisio yes|no    yes: enable the admin socket for the optional Ervisio Console plugin
  --runner yes|no     yes: start the built-in Actions runner (jobs in Docker
                      containers through the host Docker socket; default yes)
  --updater yes|no    yes: start the updater, which installs new releases from
                      Admin > Updates (it gets the Docker socket; default yes)
USAGE
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --non-interactive) non_interactive=1 ;;
    --admin-email) admin_email="${2:?--admin-email needs a value}"; shift ;;
    --url) url="${2:?--url needs a value}"; shift ;;
    --ervisio) ervisio="${2:?--ervisio needs yes or no}"; shift ;;
    --runner) runner="${2:?--runner needs yes or no}"; shift ;;
    --updater) updater="${2:?--updater needs yes or no}"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
  shift
done

case "$ervisio" in ""|yes|no) ;; *) echo "--ervisio must be yes or no" >&2; exit 2 ;; esac
case "$runner" in ""|yes|no) ;; *) echo "--runner must be yes or no" >&2; exit 2 ;; esac
case "$updater" in ""|yes|no) ;; *) echo "--updater must be yes or no" >&2; exit 2 ;; esac

command -v docker >/dev/null || { echo 'Install Docker Engine / Docker Desktop and try again.' >&2; exit 1; }
docker compose version >/dev/null
docker info >/dev/null

ask() { # ask VAR PROMPT DEFAULT
  local var=$1 prompt=$2 def=$3 reply
  if [[ -n "${!var}" || $non_interactive -eq 1 || ! -t 0 ]]; then
    printf -v "$var" '%s' "${!var:-$def}"
    return
  fi
  read -r -p "$prompt [$def]: " reply
  printf -v "$var" '%s' "${reply:-$def}"
}

rand_hex() { # rand_hex BYTES
  if command -v openssl >/dev/null; then openssl rand -hex "$1"
  else head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; fi
}

ask url "Public URL" "http://localhost:3400"
# A re-run keeps the earlier answers as defaults.
env_prev() { [[ -f .env ]] && sed -n "s/^$1=//p" .env | tail -n1 || true; }
prev_ervisio=no
[[ "$(env_prev ERVISIO_SOCKET_DIR)" == /run/ervisio-repo ]] && prev_ervisio=yes
prev_profiles=",$(env_prev COMPOSE_PROFILES),"
prev_runner=yes
[[ -f .env && "$prev_profiles" != *,runner,* ]] && prev_runner=no
prev_updater=yes
[[ -f .env && "$prev_profiles" != *,updater,* ]] && prev_updater=no
ask ervisio "Enable the admin socket for the Ervisio Console plugin (optional) (yes/no)" "$prev_ervisio"
case "$ervisio" in yes|no) ;; *) echo "--ervisio must be yes or no" >&2; exit 2 ;; esac
ask runner "Start the built-in Actions runner (jobs run in Docker containers) (yes/no)" "$prev_runner"
case "$runner" in yes|no) ;; *) echo "--runner must be yes or no" >&2; exit 2 ;; esac
ask updater "Start the updater, for updates from Admin > Updates (it gets the Docker socket) (yes/no)" "$prev_updater"
case "$updater" in yes|no) ;; *) echo "--updater must be yes or no" >&2; exit 2 ;; esac
url="${url%/}"
case "$url" in http://*|https://*) ;; *) echo "The URL must start with http:// or https://" >&2; exit 2 ;; esac

uid=$(id -u); gid=$(id -g)
mkdir -p config data/postgres data/repo data/runner run
chmod 700 config

# Master key: encrypts secrets at rest. Losing it makes them unrecoverable.
if [[ ! -s config/master.key ]]; then
  (umask 077; rand_hex 32 > config/master.key)
  echo 'Created config/master.key: back it up somewhere safe.'
fi
chmod 600 config/master.key

# .env: the keys below are managed here; every other key of an existing .env
# (ERVISIO_VERSION, RUNNER_*, custom ones) is kept as it is, and the
# password, bind address and ports keep their earlier values.
pg_password=$(env_prev POSTGRES_PASSWORD)
pg_password="${pg_password:-$(rand_hex 24)}"
bind_address=$(env_prev BIND_ADDRESS)
bind_address="${bind_address:-127.0.0.1}"
app_port=$(env_prev APP_PORT)
ssh_port=$(env_prev SSH_PORT)
data_dir=$(env_prev ERVISIO_DATA_DIR)
# With the Ervisio Console plugin the socket must sit where the plugin looks for it.
socket_dir=./run
[[ "$ervisio" == yes ]] && socket_dir=/run/ervisio-repo
docker_gid=0
if [[ -S /var/run/docker.sock ]]; then
  docker_gid=$(stat -c %g /var/run/docker.sock 2>/dev/null || stat -f %g /var/run/docker.sock 2>/dev/null || echo 0)
fi
# COMPOSE_PROFILES makes a plain `docker compose up` include the runner and
# the updater; other profiles already listed are kept.
profiles=()
IFS=, read -r -a old_profiles <<<"$(env_prev COMPOSE_PROFILES)"
for p in "${old_profiles[@]}"; do
  [[ -n "$p" && "$p" != runner && "$p" != updater ]] && profiles+=("$p")
done
[[ "$runner" == yes ]] && profiles+=(runner)
[[ "$updater" == yes ]] && profiles+=(updater)
managed='^(POSTGRES_PASSWORD|ERVISIO_UID|ERVISIO_GID|ERVISIO_DATA_DIR|ERVISIO_SOCKET_DIR|ERVISIO_DEPLOY_DIR|BIND_ADDRESS|APP_PORT|SSH_PORT|DOCKER_GID|COMPOSE_PROFILES)='
(umask 077
{
  cat <<ENV
POSTGRES_PASSWORD=$pg_password
ERVISIO_UID=$uid
ERVISIO_GID=$gid
ERVISIO_DATA_DIR=${data_dir:-./data}
ERVISIO_SOCKET_DIR=$socket_dir
ERVISIO_DEPLOY_DIR=$(pwd)
BIND_ADDRESS=$bind_address
APP_PORT=${app_port:-3400}
SSH_PORT=${ssh_port:-2222}
DOCKER_GID=$docker_gid
ENV
  if [[ ${#profiles[@]} -gt 0 ]]; then
    (IFS=,; echo "COMPOSE_PROFILES=${profiles[*]}")
  fi
  [[ -f .env ]] && grep -Ev "$managed" .env | grep -v '^[[:space:]]*$' || true
} > .env.new
mv -f .env.new .env
)
chmod +x update.sh 2>/dev/null || true

plugin_socket=""
[[ "$ervisio" == yes ]] && plugin_socket="/run/ervisio-repo/api.sock"

# A reverse proxy in front of the app forwards the address of each visitor;
# without trusting it they all look like one address and share the sign-in
# limits. While the app is published on a loopback address, only this machine
# and its containers can reach it, so every private peer is such a proxy.
trusted_proxies=""
case "$bind_address" in
  127.*|::1|localhost)
    trusted_proxies='trusted_proxies = ["127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"]' ;;
esac

# The first account you register becomes the instance administrator, so
# invite-only registration is safe to enable from the start.
if [[ ! -f config/config.toml ]]; then
  cat > config/config.toml <<TOML
# Generated by setup.sh. Any key can be overridden with EREPO_<SECTION>_<KEY>.
[server]
public_url = "$url"
listen = "0.0.0.0:3400"
ssh_listen = "0.0.0.0:2222"
plugin_socket = "$plugin_socket"
${trusted_proxies:+# Reverse proxies whose X-Forwarded-For is trusted. Safe while BIND_ADDRESS in
# .env is a loopback address; list only your proxy if you change it.
$trusted_proxies
}
[security]
master_key_file = "/etc/ervisio-repo/master.key"
registration = "invite"

[log]
level = "info"
format = "json"

# Local storage on the host data directory. Add a remote target for protection
# against disk failures.
[[storage.target]]
name = "hot"
kind = "local"
path = "/var/lib/ervisio-repo/data"
budget = "50GB"

[storage.policy.git]
primary = "hot"

[storage.policy.actions]
primary = "hot"
TOML
  echo 'Created config/config.toml.'
else
  echo 'Kept the existing config/config.toml.'
  # Older versions of this script left the trusted proxies out.
  if [[ -n "$trusted_proxies" ]] && ! grep -Eq '^[[:space:]]*trusted_proxies[[:space:]]*=' config/config.toml \
    && grep -Eq '^\[server\][[:space:]]*$' config/config.toml; then
    awk -v line="$trusted_proxies" '{ print } /^\[server\][[:space:]]*$/ && !done { print line; done = 1 }' \
      config/config.toml > config/config.toml.new
    mv -f config/config.toml.new config/config.toml
    echo 'Added server.trusted_proxies, so that visitors keep their address behind the reverse proxy.'
  fi
fi
[[ -n "$trusted_proxies" ]] || grep -Eq '^[[:space:]]*trusted_proxies[[:space:]]*=' config/config.toml \
  || echo "Note: behind a reverse proxy, list its address in server.trusted_proxies (config/config.toml)."
chmod 640 config/config.toml 2>/dev/null || true

# Use the published image; if it cannot be pulled, build it from this checkout
# so a stale local image is never started by mistake.
if ! docker compose pull --quiet app; then
  echo "Could not pull the published image, building it from this checkout."
  docker compose build app
fi
docker compose up -d --wait --wait-timeout 300 postgres app

# Built-in runner: the server CLI mints an instance registration token (valid
# for actions.registration_token_ttl, 1h by default) into a 0600 file the
# runner reads on its first start and deletes after registering.
if [[ "$runner" == yes ]]; then
  if [[ -s data/runner/.runner ]]; then
    echo 'The built-in runner is already registered (data/runner/.runner).'
  else
    (umask 077; docker compose exec -T app ervisio-repo actions runner-token --scope instance \
      --config /etc/ervisio-repo/config.toml > data/runner/registration-token)
    echo 'Created a registration token for the built-in runner.'
  fi
fi
docker compose up -d --wait --wait-timeout 300

echo
echo "Ervisio Repo is running at $url"
echo "  1. Open the URL and register: the first account becomes the administrator."
[[ -n "$admin_email" ]] && echo "     Use $admin_email for that account."
echo "  2. Behind Caddy: ervisio-repo caddy setup --host <your-domain> (see docs/install.md)."
if [[ "$runner" == yes ]]; then
  echo "  3. The built-in runner 'builtin' runs jobs for every repository (Admin > Runners)."
  echo "     Add more machines from Admin > Runners > New runner."
else
  echo "  3. Actions runner: re-run ./setup.sh --runner yes, or add one from Admin > Runners."
fi
echo "  4. Stop with: docker compose stop. Optional: --profile backup."
if [[ "$updater" == yes ]]; then
  echo "  5. Updates: Admin > Updates installs new releases (the updater container is running)."
else
  echo "  5. Updates: ./update.sh, or re-run ./setup.sh --updater yes to update from Admin > Updates."
fi
