import { cpSync, existsSync, mkdirSync, rmSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

// Generated/static assets are synced into static/ before dev, start and build
// (both targets are gitignored):
//   ../images/en      -> static/images/en       (English UI screenshots, repo root)
//   ../images/cn      -> static/images/cn       (Chinese UI screenshots, repo root)
//   ./openapi         -> static/openapi         (edition OpenAPI specs for the API reference page)
const here = dirname(fileURLToPath(import.meta.url));

function sync(source, target, label) {
  if (!existsSync(source)) {
    console.error(`sync-assets: source directory not found: ${source}`);
    process.exit(1);
  }
  rmSync(target, { recursive: true, force: true });
  mkdirSync(target, { recursive: true });
  cpSync(source, target, { recursive: true });
  console.log(`sync-assets: copied ${label}: ${source} -> ${target}`);
}

sync(resolve(here, '../../images/en'), resolve(here, '../static/images/en'), 'English screenshots');
sync(resolve(here, '../../images/cn'), resolve(here, '../static/images/cn'), 'Chinese screenshots');
sync(resolve(here, '../openapi'), resolve(here, '../static/openapi'), 'openapi');
