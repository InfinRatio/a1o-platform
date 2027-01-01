# Database deployment and switching

This guide is for operators with access to the host's deployment configuration. For a new Docker Compose installation, the default file starts A1O Platform and PostgreSQL 17. Redis is optional. A direct binary or container launch still uses SQLite when `SQL_DSN` is empty, so existing standalone installations keep using their database.

## Choose a deployment

Run Compose commands from the same project directory. Use the same Compose project name as before if you set one explicitly.

| Database | Configuration | Start or apply configuration |
| --- | --- | --- |
| Bundled PostgreSQL | Set a strong `POSTGRES_PASSWORD` in the project's environment or `.env` before first launch. Retain it on later launches. PostgreSQL data is mounted from `./data/postgres`. The database is reachable only on the Compose network by default. | `docker compose up -d` |
| Existing PostgreSQL | Set `SQL_DSN` to a `postgres://` URL for an existing application database and a role permitted to run schema migrations. Use verified TLS for remote database connections and URL-encode credentials in the URL. | `docker compose -f docker-compose.external.yml up -d` |
| Existing MySQL | Set `SQL_DSN` to a MySQL DSN for an existing application database and a user permitted to run schema migrations. | `docker compose -f docker-compose.external.yml up -d` |
| SQLite | Set persistent `SESSION_SECRET`. The standalone file explicitly disables SQL_DSN/log DSN/Redis and stores its DB at `./data/a1o-platform/a1o-platform.db` unless customized. | `docker compose -f docker-compose.sqlite.yml up -d` |
| Previously bundled MySQL and Redis | Keep the existing credentials and `./data/mysql`. The legacy file retains the service names and mounts. | `docker compose -f docker-compose.mysql.yml up -d` |

The default Compose file always connects the app to its bundled PostgreSQL. To use an external service, choose the external file explicitly. Set `REDIS_CONN_STRING` only if connecting to an existing Redis service. Use the same Compose file for future app updates and configuration changes. If the deployment uses older `one-api` names or paths, retain its existing configuration and storage locations until they have been backed up and migrated separately.

## Deploy a prebuilt image from GHCR

New releases build images for `linux/amd64` and `linux/arm64`; older tags may still be amd64 only. Use the Compose files from a checkout that supports `A1O_IMAGE`. For a new installation, copy `.env.example` to `.env` and configure the database and session secret as described in the README. For an existing installation, keep its Compose project name, database configuration, and data directories. If your deployment uses an image under the former GitHub owner, change `A1O_IMAGE` to the InfinRatio image below when upgrading. Existing source checkouts can update their remote with `git remote set-url origin https://github.com/InfinRatio/a1o-platform.git`.

1. Set `A1O_IMAGE=ghcr.io/infinratio/a1o-platform:v0.1.0-beta.6` in the project’s `.env` to pin the historical Beta shown in this example. For a new installation replace that reference in both commands with the selected release tag. The new publishing workflow updates `latest` and `stable` only for final version tags. Before the first such release, an existing `latest` can still point to a Beta. See [release checks](release.md).
2. Pull and start the pinned image with bundled PostgreSQL. Use the same reference in `docker pull` that you set in `.env`.

   ```sh
   docker pull ghcr.io/infinratio/a1o-platform:v0.1.0-beta.6 && docker compose up -d --no-build
   ```

   For an existing SQLite or external database, retain its Compose file and use `docker compose -f docker-compose.external.yml up -d --no-build` after a successful pull. For existing bundled MySQL deployments, use `docker compose -f docker-compose.mysql.yml up -d --no-build` after a successful pull.

3. Verify `docker compose ps` with the same Compose file, then open `http://localhost:3000/admin/setup` for a new site or sign in to the existing site. On versions with an installation code, enter the configured `SETUP_CODE` or read the current random code from the application startup log.

For later image updates, edit `A1O_IMAGE` if you use a pinned tag, pull the chosen reference, and repeat the same Compose command with `--no-build`. Leave `A1O_IMAGE` unset to use the source build instead. On other architectures, build from source or use the matching binary from the release page.

## Switch an existing installation

**First decide whether the target already contains the site's data.** For an upgrade that keeps the same database, select the matching deployment above. For a separate, empty installation, use a separate deployment directory and application data mount. Changing `SQL_DSN` only changes the connection. The application's startup migrations create or update schema in that database and do not copy data from another one.

For a switch that must preserve data, the operator should:

1. Schedule a maintenance window and stop writes. Stop all application instances and workers, keeping the old database available for backup and transfer. Record any unsettled online payments and pending media or Work jobs.
2. Back up the original database, application data directory, and deployment configuration, including the credentials and encryption key versions the application needs to read existing records. Back up the separate log database as well if `LOG_SQL_DSN` is set. Keep the previous containers' configuration and data paths available for recovery.
3. Transfer and verify data in a separate target database using tools appropriate to the source and target engines. A cross-engine transfer requires schema, data type, and ID sequence checks. Keep the old database and files intact until verification is complete.
4. Start the app with the selected Compose file or updated environment. Before opening traffic, verify existing administrator login, user balances and orders, sample conversations, media files, and the next generated record IDs. Reconcile payments that settled during the maintenance window against the gateway records.
5. If any check fails, keep writes paused and restore the previous connection and application configuration. If the target has already accepted writes, reconcile them before switching back to avoid losing newer records.

These deployment modes use the existing database engines and application data paths. They do not include an admin-console database switch, live connection replacement, or an automatic cross-engine data transfer.

## Standalone SQLite quickstart

For a new small deployment, keep database, media and attachments on the same
mounted data directory. Copy `.env.example` to `.env`; set a persistent secret
(e.g. `openssl rand -hex 32`) and restrict the file's permissions. For access
behind a local HTTPS reverse proxy set `A1O_BIND_ADDRESS=127.0.0.1`.

```sh
docker compose -f docker-compose.sqlite.yml up -d
docker compose -f docker-compose.sqlite.yml logs a1o-platform
```

Open `/admin/setup` and enter the setup code. If upgrading an existing deployment,
do not change its Compose file, project name, custom database path or data
directory without backing up and verifying the mapped files. Compose healthchecks
in this checkout use `/healthz` (which checks configured datastores); use the
Compose file from the pinned release if running an older image without that route.

## Offline SQLite backup and staged restore

The dependency-free Python CLI verifies SHA-256 file inventories and SQLite
integrity, preserves application data such as attachments, and refuses symlinks,
nested destinations and existing restore targets. **It requires all application
writers and workers be stopped** to keep database and file snapshots consistent.
It does not stop or start services. It supports the standalone SQLite layout;
for external PostgreSQL/MySQL use their own dump/restore tools as above.

```sh
docker compose -f docker-compose.sqlite.yml stop
python3 scripts/a1o-admin.py backup --data-dir ./data/a1o-platform   --output ./backup-2027-01-01 --offline
python3 scripts/a1o-admin.py check ./backup-2027-01-01
python3 scripts/a1o-admin.py restore ./backup-2027-01-01   --output ./restored-data --confirm-restore
```

For a custom SQLite path under the data directory pass `--sqlite path/to/db`;
for a separate SQLite log file in the same data directory pass `--log-db` as
well. Restore always creates a new, previously nonexistent directory; it never
overwrites the live data. Validate the candidate in an isolated deployment and
then switch the mount in a maintenance window, retaining the original.

A backup contains private database and media content. Restrict its access and
encrypt it at rest and in transit. `.env` files are deliberately excluded;
independently secure and back up the deployment configuration, credential
encryption keys and session secret, external log database (if any), and the
previous image version. A backup check verifies consistency, not authenticity:
store it in trusted storage inaccessible to an attacker.

After an upgrade or staged restore, before returning traffic:

```sh
python3 scripts/a1o-admin.py health --url http://127.0.0.1:3000   --require-initialized --expect-version vX.Y.Z --wait 60
```

Replace the example version with the candidate tag (or use
`--expect-revision` for a source build). The public readiness endpoint exposes
only a boolean and uses no paid provider calls; verify sample user balances,
credentials, and media separately as described above.
