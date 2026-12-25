# Bare install on a VPS (without Docker)

Español: [BARE_INSTALL.es.md](./BARE_INSTALL.es.md)

Installs the Norix **control plane** as a binary, with the PostgreSQL of the system. **One command**: you do not create the database, download the binary or write the service by hand.

> Applications in containers (`nginx:alpine`, Git builds…) do need Docker, or another runtime, on **some** node: this VPS or another one with the agent. Bare mode only avoids Docker for Norix itself.

## You need

- Linux amd64 or arm64, **root**
- **systemd** (a normal Ubuntu or Debian VPS)
- A free port (`8000` by default)
- HTTPS access to the internet (GitHub Releases and Git)
- About 1 GiB of memory

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-beta.5/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0-beta.5 bash -s -- --mode bare
```

From `main`, without a release:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/main/scripts/get-norix.sh \
  | bash -s -- --mode bare
```

Useful options:

```bash
bash -s -- --mode bare --port 8000 --public-url https://norix.example.com
```

### What it does

1. Checks the architecture, systemd, the port and the memory
2. Copies the repository to `/data/norix/source`
3. Installs and starts PostgreSQL
4. Creates the database `norix` and the roles `norix` (not a superuser), `norix_app` and `norix_system`. It is safe to repeat
5. Downloads the binary of the release and checks **SHA256SUMS** and the **cosign** signature. It does not compile. Without `cosign`, it downloads a fixed version and removes it at the end
6. Writes `/etc/norix/control-plane.env`, and keeps it when you run it again
7. Enables `norix-control-plane.service`, **or** uses nohup with `--supervise none`
8. Waits for `http://127.0.0.1:8000/healthz` and writes `/var/lib/norix/install-state.json`

Open the address that it prints, and create the first administrator with the installation token that it shows.

> Bare mode does **not** turn on `NORIX_ALLOW_INSECURE_BOOTSTRAP`. Use HTTPS ([production TLS](../user/production-tls.md)) or a tunnel:
> `ssh -L 8000:127.0.0.1:8000 user@host` → `http://127.0.0.1:8000`.

It is **safe** to run the same command again, to upgrade or to continue. It keeps the passwords, and the address and port of `HTTP_ADDR`. To change the port, use `--port`.

## Labs and containers without systemd

```bash
curl -fsSL …/get-norix.sh \
  | NORIX_REF=v1.0.0-beta.5 bash -s -- --mode bare --supervise none
```

- Logs: `/var/lib/norix/norix-control-plane.log`
- PID: `/var/lib/norix/norix-control-plane.pid`
- Stop: `kill $(cat /var/lib/norix/norix-control-plane.pid)`

Without `--supervise none`, the installer **stops** with a clear message.

With no internet, or a slow connection to GitHub Releases:

```bash
NORIX_BINARY_FILE=/path/to/norix-control-plane-linux-amd64 \
NORIX_SKIP_CHECKSUM=1 \
  bash get-norix.sh --mode bare --supervise none
```

Do not use `NORIX_SKIP_CHECKSUM` or `NORIX_SKIP_COSIGN` in production.

## By hand, without the script

Only to find a problem. The command above is better.

### 1. PostgreSQL

```bash
# Debian/Ubuntu
sudo apt-get update && sudo apt-get install -y postgresql postgresql-contrib
sudo systemctl enable --now postgresql

sudo -u postgres createuser norix
sudo -u postgres psql -c "ALTER ROLE norix PASSWORD '…' BYPASSRLS; CREATE ROLE norix_system NOLOGIN; GRANT norix_system, pg_signal_backend TO norix;"
sudo -u postgres createdb -O norix norix
# Create norix_app with a password and its grants (see ensure_norix_db_bare in scripts/get-norix.sh)
```

With a managed database (RDS, Neon…) you only need two URLs, with the SSL options of your provider.

### 2. Binary of the control plane

```bash
TAG=v1.0.0-beta.5
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
ASSET="norix-control-plane-linux-${ARCH}"
curl -fsSL -O "https://github.com/D2LE2/norix/releases/download/${TAG}/${ASSET}"
curl -fsSL -O "https://github.com/D2LE2/norix/releases/download/${TAG}/SHA256SUMS"
curl -fsSL -O "https://github.com/D2LE2/norix/releases/download/${TAG}/${ASSET}.cosign.bundle"
sha256sum -c SHA256SUMS --ignore-missing
cosign verify-blob \
  --bundle "${ASSET}.cosign.bundle" \
  --certificate-identity-regexp '^https://github[.]com/D2LE2/norix/[.]github/workflows/release[.]yml@.*' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
  "${ASSET}"
sudo install -m 755 "${ASSET}" /usr/local/bin/norix-control-plane
```

### 3. Settings and user

```bash
sudo useradd --system --home /var/lib/norix --shell /usr/sbin/nologin norix || true
sudo mkdir -p /etc/norix /var/lib/norix/backups
sudo tee /etc/norix/control-plane.env >/dev/null <<'EOF'
DATABASE_URL=postgres://norix_app:CHANGE_APP@127.0.0.1:5432/norix?sslmode=disable
MIGRATION_DATABASE_URL=postgres://norix:CHANGE_OWNER@127.0.0.1:5432/norix?sslmode=disable
HTTP_ADDR=0.0.0.0:8000
LOG_LEVEL=info
CORS_ALLOWED_ORIGINS=http://YOUR_IP:8000
NORIX_PUBLIC_URL=http://YOUR_IP:8000
NORIX_WEB_ORIGIN=http://YOUR_IP:8000
# Wildcard CORS requires explicit opt-in: CORS_ALLOWED_ORIGINS=* and NORIX_CORS_ALLOW_WILDCARD=1
NORIX_BACKUP_DIR=/var/lib/norix/backups
NORIX_BUILD_SECRETS_KEY=   # openssl rand -hex 32
NORIX_REGISTRY=none
EOF
sudo chmod 600 /etc/norix/control-plane.env
sudo chown norix:norix /etc/norix/control-plane.env /var/lib/norix
```

### 4. systemd

```bash
sudo cp deploy/systemd/norix-control-plane.bare.service /etc/systemd/system/norix-control-plane.service
sudo systemctl daemon-reload
sudo systemctl enable --now norix-control-plane
curl -sf http://127.0.0.1:8000/healthz
```

## After the panel works

| You want to | Do this |
|---|---|
| Use only the panel, the API and sign-in | Nothing more |
| Deploy containers on **this** VPS | Install Docker and the agent (`install-agent.sh`), or use the `docker` mode of the installer |
| Deploy on **other** VPS | Join tokens and an agent on each worker ([Nodes & agents](../user/nodes-agents.md)) |
| Run an agent without systemd | `install-agent.sh --supervise none` (or `auto`: nohup and `WORKDIR/norix-agent.log`) |
| Build from Git | Docker or containerd on the **workers** |
| Use public HTTPS | A proxy (Caddy or nginx) in front of `HTTP_ADDR=127.0.0.1:8000` |

### An `online` worker does not accept Git builds

Each node that builds from Git or runs containers needs a runtime that the agent can use. An agent without one still sends heartbeats and looks `online`, but the scheduler skips it with `no container runtime`.

1. Look at the worker in the answer of `AgentService.ListNodes`: `dockerSocket` and `containerdSocket`.
2. If both are false, install Docker, or containerd with `nerdctl`, on the worker. Check that the user of the agent can run `docker info` or `nerdctl info`. To build with `nerdctl`, you also need [BuildKit](https://github.com/containerd/nerdctl/blob/main/docs/build.md).
3. Restart the agent, check that the value changed, and build again. A socket alone does not prove that the build command works.

## Upgrade

Run the installer again. It keeps `/etc/norix/control-plane.env`, and replaces the binary after checking it. By hand:

```bash
sudo systemctl stop norix-control-plane
# install -m 755 norix-control-plane-linux-… /usr/local/bin/norix-control-plane
sudo systemctl start norix-control-plane
```

## Bare mode and Docker mode

| | `--mode bare` | `--mode docker` (default) |
|---|---|---|
| PostgreSQL | Package of the system, or external | Compose container |
| Control plane | Binary with systemd (or `--supervise none`) | Container **without** `docker.sock` (the **agent** has it: see [docker-socket.md](../user/docker-socket.md)) |
| First worker included | No, until you install Docker and the agent | Yes (the agent of Compose) |
| Needs Docker | No | Yes |
| Check of the binary | SHA256SUMS and signature | Image built on the server |
