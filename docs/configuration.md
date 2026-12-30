# Configuration

`tslinks` loads configuration in the following precedence order (lowest to highest):

1. Built-in defaults
2. Optional YAML file (`--config <path>`, or `TSLINKS_CONFIG` if `--config` is not passed)
3. Environment variables
4. `--listen-dev` CLI flag (overrides `listen_dev` in YAML)

## CLI Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--config` | `""` | Optional path to a YAML configuration file (falls back to `TSLINKS_CONFIG`) |
| `--listen-dev` | `""` | Local loopback listen address for dev/preview without `tsnet` (never for production) |
| `--version` | `false` | Print `tslinks <version>` and exit |

## Environment Variables & YAML Keys

| Environment Variable | YAML Key | Default | Notes |
| --- | --- | --- | --- |
| `TSLINKS_CONFIG` | *(none)* | `""` | Path to YAML config file when `--config` is omitted |
| `TSLINKS_DATA_DIR` | `data_dir` | `./data` | Stores SQLite DB (`<data_dir>/tslinks.db`) and `tsnet` state (`<data_dir>/tsnet/<slug>`) |
| `TSLINKS_NAMESPACES` | `namespaces` | `[]` | Bootstrap namespace slugs (comma-separated in env, list in YAML). Strict lowercase RFC-1123 single labels; duplicates are deduplicated |
| `TSLINKS_AUTHKEY` / `TS_AUTHKEY` | `auth_key` | `""` | Optional auth key for initial node registration. `TSLINKS_AUTHKEY` takes precedence over `TS_AUTHKEY` |
| `TS_CLIENT_SECRET` | `client_secret` | `""` | Tailscale OAuth client secret; when non-empty, enables dynamic namespace creation in `/.admin` |
| `TS_ADVERTISE_TAGS` | `advertise_tags` | `[]` | Tags advertised by `tsnet` nodes (comma-separated in env, list in YAML) |
| `TS_CONTROL_URL` | `control_url` | `""` | Optional custom control server URL |
| `TSLINKS_ADMIN_LOGIN` | `admin_login` | `""` | Admin login (lowercased/trimmed). Required on new installs; existing `admin_login` values persisted in SQLite are preserved. First-visitor bootstrap is disabled |
| `TSLINKS_EXTRA_HOSTS` | `extra_hosts` | `[]` | Additional allowed `Host` header values (comma-separated in env, list in YAML) beyond namespace slug, MagicDNS FQDN, and tailnet IPs |
| `TSLINKS_ENABLE_TLS` | `enable_tls` | `false` | Parsed with `strconv.ParseBool`. Enables `ListenTLS(":443")` alongside `:80` (falls back to `:80` if unavailable) |
| `TSLINKS_HEALTH_INTERVAL` | `health_interval` | `60s` | Go duration (e.g. `60s`, `2m`). `0` disables background probes; negative values error; positive values below `15s` are clamped to `15s` |
| *(flag only)* | `listen_dev` | `""` | Local dev/preview bind address without `tsnet`; `--listen-dev` overrides this key |

> At least one namespace must exist in the database or `namespaces` / `TSLINKS_NAMESPACES` unless running with `--listen-dev` (which auto-creates a `dev` namespace if none exist).

## Example YAML File

```yaml
data_dir: /data
namespaces:
  - homelab
  - personal
admin_login: you@example.com
enable_tls: false
health_interval: 60s
# Optional: reusable auth key OR OAuth credentials for dynamic namespaces
# auth_key: tskey-auth-...
# client_secret: tskey-client-...
# advertise_tags:
#   - tag:tslinks
# control_url: https://control.example.com
```

Run with:

```bash
tslinks --config /etc/tslinks/config.yaml
```

## Namespace Access Policies

New bootstrap namespaces default to `read_policy: tailnet` and `edit_policy: owner_only`. Policies can be adjusted per namespace in `/.admin` or via `PUT /.api/namespaces/{slug}`:

- **`read_policy`**:
  - `tailnet`: any authenticated caller (including tagged devices) can read links.
  - `owner_only`: only the namespace owner and global admin can read links.
  - `allowlist`: owner, global admin, and callers matching `allowlist` entries (logins or `tag:...` entries).
- **`edit_policy`**:
  - `owner_only`: only the namespace owner and global admin can create, edit, import, or delete links.
  - `shared_tailnet`: any authenticated **non-tagged** same-tailnet user can edit links.
  - `allowlist`: owner, global admin, and callers matching `allowlist` entries (logins or `tag:...` entries).

Cross-tailnet shared nodes are denied under `tailnet` and `shared_tailnet` policies, never receive admin or owner rights, ignore `tag:` allowlist entries, and are permitted only when their login is explicitly listed in an `allowlist` policy.

## OAuth Setup for Dynamic Namespaces

To create new namespaces from `/.admin` without restarting `tslinks` or pasting interactive login URLs:

1. In your Tailscale ACL policy, define a tag (for example `tag:tslinks`) and authorize your admin/group as tag owner.
2. In the Tailscale admin console, create an OAuth client with **Devices -> Core** write permission scoped to that tag.
3. Configure `TS_CLIENT_SECRET` (or `client_secret`) and `TS_ADVERTISE_TAGS` (for example `tag:tslinks`).

When `client_secret` is non-empty, `tslinks` marks `can_create_dynamic: true` and passes both `ClientSecret` and `AdvertiseTags` to each `tsnet.Server`. If neither `auth_key` nor `client_secret` is configured, nodes still start and expose their interactive `NeedsLogin` URL in `/.admin` and stdout logs.

## `golink` JSON / JSONL Import & Export

`POST /.api/import` (max 5 MiB) accepts three formats:

1. A JSON array (`[...]`)
2. A wrapper object (`{"links":[...]}`)
3. Newline-delimited JSON (JSONL, matching `tailscale/golink` `/.export`)

Each record supports standard `golink` fields plus optional `tslinks` metadata:

```json
{"Short":"grafana","Long":"http://100.64.0.10:3000","Created":"2026-01-15T12:00:00Z","LastEdit":"2026-02-01T08:30:00Z","Owner":"alice@example.com","title":"Grafana","description":"Metrics dashboards","tags":["monitoring","homelab"],"allow_path_append":true}
```

- Invalid rows are skipped and returned in the response's `errors` array without aborting valid rows.
- `GET /.api/export` downloads a JSON array; pass `?format=jsonl` for newline-delimited JSON.
