# Docker Compose full-stack deployment (moved to build warehouse)

This repository only retains **local development infrastructure**: `deploy/compose/docker-compose.dev-infra.yml` (only `postgres` + `redis`) and `deploy/dev/*` development scripts (see [Local source code development and deployment](/deploy/local-dev)).

The construction of business images (`admin-api`, `jobs-runner`, `admin-web`, `postgres`), Compose full-stack orchestration, k3s manifest, release products and `release.lock.json`/BOM are all maintained in the [dragzer/build](https://github.com/dragzer/build) warehouse, which is completed by `dzb` CLI based on the installed staging root directory.

## Attribution quick check

| content | Current location |
| --- | --- |
| Image Dockerfile | `dragzer/build` of `targets/{server/admin-api,server/jobs-runner,admin-web,postgres}` |
| Full stack Compose (local/production infrastructure) | `dragzer/build` of `deploy/local/compose/{docker-compose.yml,docker-compose.local.yml}` and `deploy/prod/compose/docker-compose.prod-infra.yml` |
| Deployment script (`up.sh`/`ps.sh`/`logs.sh`/`down.sh`/`reset.sh`) | `dragzer/build` of `deploy/local/` (Windows `.bat` wrappers call WSL bash) |
| k3s manifests and scripts | `dragzer/build` of `deploy/prod/k3s/` |
| Assembly, verification, packaging, distribution | `dzb` CLI (see `dragzer/build/README.md` and `docs/deploy.md`) |
| Local development infrastructure (postgres + redis) | This warehouse `deploy/compose/docker-compose.dev-infra.yml` |
| RLS roles and authorization SQL | This warehouse `deploy/db/postgres-init.sql` |

## Database initialization conventions you still need to know

`deploy/db/Dockerfile.postgres` in this warehouse bakes the SQL file into the image `/docker-entrypoint-initdb.d/`:

```dockerfile
COPY server/migrations/*.sql /docker-entrypoint-initdb.d/
COPY deploy/db/postgres-init.sql /docker-entrypoint-initdb.d/999_roles.sql
```

- Benefits: It does not rely on the host directory of Docker Desktop, bind mount file sharing (the library can also be started directly on Windows unshared paths or CI runner).
- `999_roles.sql` is deliberately executed after all `00N_*.sql` migrations to ensure that when it resets table/function ownership to `dragz_migrate` and authorizes `dragz_app`/`dragz_platform`, all tables created by migration already exist.
- The SQL in the mirror is only executed once when the data volume is empty for the first time (initdb mechanism). Subsequent changes to `server/migrations/` will not automatically apply to the existing volume. Instead, the `schema_migration` ledger increment when `admin-api` is started will be used to complete the new number migration. Plugin migration is executed as `dragz_migrate` when initiated by `admin-api`.

## Production deployment

For formal deployment (Compose full stack, K3s, monitoring alarms, online reinforcement), please read the deployment document of `dragzer/build` directly:

- `dragzer/build/docs/deploy.md` (image construction, Compose startup, k3s process, deployment package)
- `dragzer/build/docs/release.md` (released with `release.lock.json`/BOM)
- `dragzer/build/docs/secrets.md` (production key and strong checksum)
