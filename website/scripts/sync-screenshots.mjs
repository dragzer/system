import { cpSync, existsSync, mkdirSync, rmSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

// Screenshots live only at the repository root (../screenshots). Docusaurus
// serves everything under static/ at the site root, so the clean copy has to
// land in static/screenshots/ (gitignored) before dev/start/build.
const here = dirname(fileURLToPath(import.meta.url));
const source = resolve(here, '../../screenshots');
const target = resolve(here, '../static/screenshots');

if (!existsSync(source)) {
  console.error(`sync-screenshots: source directory not found: ${source}`);
  process.exit(1);
}

rmSync(target, { recursive: true, force: true });
mkdirSync(target, { recursive: true });
cpSync(source, target, { recursive: true });
console.log(`sync-screenshots: copied ${source} -> ${target}`);
