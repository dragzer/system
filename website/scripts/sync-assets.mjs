import { cpSync, existsSync, mkdirSync, rmSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

// Generated/static assets are synced into static/ before dev, start and build
// (both targets are gitignored):
//   ../screenshots     -> static/screenshots     (English UI screenshots, repo root)
//   ../screenshots-zh  -> static/screenshots-zh  (Chinese UI screenshots, repo root)
//   ./openapi          -> static/openapi         (edition OpenAPI specs for the API reference page)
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

sync(resolve(here, '../../screenshots'), resolve(here, '../static/screenshots'), 'screenshots');
sync(resolve(here, '../../screenshots-zh'), resolve(here, '../static/screenshots-zh'), 'Chinese screenshots');
sync(resolve(here, '../openapi'), resolve(here, '../static/openapi'), 'openapi');
