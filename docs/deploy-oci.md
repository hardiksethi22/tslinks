# Deploying tslinks on Oracle Cloud (OCI ARM)

Run `tslinks` on an Oracle Cloud Always Free ARM64 (`aarch64`) instance using the hardened Docker image (`linux/arm64`). Because `tslinks` embeds `tailscale.com/tsnet` (userspace WireGuard), it needs **no inbound OCI firewall rules**, **no `/dev/net/tun`**, **no port 53 binding**, and **no reverse proxy**.

## 1. Prepare persistent storage

The container runs as non-root UID/GID `65532:65532` with a read-only root filesystem. Ensure the host data directory is owned by `65532:65532` so SQLite (WAL mode) and per-namespace `tsnet` state directories persist across restarts:

```bash
mkdir -p ~/tslinks-stack/data
sudo chown 65532:65532 ~/tslinks-stack/data
```

## 2. Create the compose stack

```bash
cat > ~/tslinks-stack/docker-compose.yml <<'EOF'
services:
  tslinks:
    image: ghcr.io/hardiksethi22/tslinks:0.2.0
    container_name: tslinks
    restart: unless-stopped
    read_only: true
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true
    environment:
      - TSLINKS_DATA_DIR=/data
      - TSLINKS_NAMESPACES=homelab,personal
      - TSLINKS_ADMIN_LOGIN=user@example.com
      - TSLINKS_HEALTH_INTERVAL=60s
      # Optional: non-interactive auth key or OAuth for dynamic UI namespaces:
      # - TS_AUTHKEY=tskey-auth-...
      # - TS_CLIENT_SECRET=tskey-client-...
      # - TS_ADVERTISE_TAGS=tag:tslinks
      # Optional: enable HTTPS (:443) when Tailscale HTTPS is enabled on your tailnet:
      # - TSLINKS_ENABLE_TLS=true
    volumes:
      - ./data:/data
EOF

docker compose -f ~/tslinks-stack/docker-compose.yml up -d
```

## 3. Approve each namespace on your tailnet

If you did not supply `TS_AUTHKEY` or `TS_CLIENT_SECRET`, `tslinks` prints one interactive Tailscale login URL per namespace without blocking sibling namespaces:

```bash
docker logs tslinks
```

Open each `https://login.tailscale.com/a/...` URL in your regular browser to join that namespace node (`http://homelab/`, `http://personal/`) to your tailnet. Once approved, identity persists under `~/tslinks-stack/data/tsnet/<slug>/`.

## 4. Back up & upgrade

```bash
# Consistent online SQLite snapshot (safe while tslinks is running in WAL mode):
docker exec tslinks /tslinks backup --db /data/tslinks.db --out /data/tslinks-backup.db

# Restore offline (stop tslinks first; rejects corrupt backups before touching tslinks.db):
docker compose -f ~/tslinks-stack/docker-compose.yml stop tslinks
docker run --rm -v ~/tslinks-stack/data:/data ghcr.io/hardiksethi22/tslinks:0.2.0 \
  restore --from /data/tslinks-backup.db --db /data/tslinks.db
docker compose -f ~/tslinks-stack/docker-compose.yml start tslinks

# Full backup including tsnet node identities (DB-only restore forces namespaces to re-register):
sudo tar -czf tslinks-backup-$(date +%F).tar.gz -C ~/tslinks-stack data

# Upgrade image:
docker compose -f ~/tslinks-stack/docker-compose.yml pull
docker compose -f ~/tslinks-stack/docker-compose.yml up -d
```
