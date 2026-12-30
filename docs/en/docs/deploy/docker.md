# Docker Compose deployment (unified in the build repository)

This repository keeps only host sources and documentation. Local development infrastructure (postgres + redis), the development CLI, image builds, full-stack Compose orchestration, k3s manifests and release artifacts all live under `deploy/` in [dragzer/build](https://github.com/dragzer/build).

## Ownership quick reference

| Content | Location |
| --- | --- |
| Local development CLI (infra / server / admin / plugin-run) | `dragzer/build/deploy/dev-cli/` |
| Local development GUI | `dragzer/build/deploy/dev-gui/` (`build/bin/dev-gui.exe`) |
| Local dev infrastructure (postgres + redis) | `dragzer/build/deploy/compose/compose.yaml` |
| RLS roles and grants SQL | `dragzer/build/deploy/config/postgres/postgres-init.sql` |
| Image Dockerfiles | `dragzer/build/deploy/docker/` |
| Deploy scripts (deploy.sh / migrate.sh / backup.sh, etc.) | `dragzer/build/deploy/scripts/` |
| k3s manifests and scripts | `dragzer/build/deploy/k8s/` |
| Staging, validation, packaging, release | `dzb` CLI (see `dragzer/build/README.md` and `docs/deploy.md`) |

For local source development see [Local source code development](/deploy/local-dev), or run `dev-gui` directly.

## Database initialization

`build/deploy/compose/compose.yaml` mounts `config/postgres/postgres-init.sql` as `/docker-entrypoint-initdb.d/10-roles.sql`. It runs once on an empty volume, creating the `dragz_app` / `dragz_migrate` / `dragz_platform` roles and handing the `public` schema to `dragz_migrate`. `deploy/scripts/migrate.sh` re-runs the idempotent script against existing databases and resets role passwords from `deploy/.env`.

## Production deployment

For production (full-stack Compose, K3s, monitoring, hardening), see the `dragzer/build` docs:

- `dragzer/build/docs/deploy.md`
- `dragzer/build/docs/release.md`
- `dragzer/build/docs/secrets.md`
