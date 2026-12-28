import { cpSync, existsSync, mkdirSync, readdirSync, statSync, unlinkSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

// English translations are authored in ../docs/en/docs and mirrored into
// Docusaurus' locale directory before dev/start/build:
//   ../docs/en/docs -> ./i18n/en/docusaurus-plugin-content-docs/current
// Incremental copy avoids bulk-deleting the target directory.
const here = dirname(fileURLToPath(import.meta.url));
const source = resolve(here, '../../docs/en/docs');
const target = resolve(here, '../i18n/en/docusaurus-plugin-content-docs/current');

function listFiles(dir, base = dir) {
  if (!existsSync(dir)) return [];
  const out = [];
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    if (statSync(full).isDirectory()) out.push(...listFiles(full, base));
    else out.push(relative(base, full).replace(/\\/g, '/'));
  }
  return out;
}

mkdirSync(target, { recursive: true });
if (existsSync(source)) {
  cpSync(source, target, { recursive: true, force: true });
  const srcFiles = new Set(listFiles(source));
  let removed = 0;
  for (const rel of listFiles(target)) {
    // Keep translation JSON (current.json) authored via write-translations;
    // only prune stale Markdown docs mirrored from ../docs/en/docs.
    if (rel.endsWith('.md') && !srcFiles.has(rel)) {
      unlinkSync(join(target, rel));
      removed++;
    }
  }
  console.log(`sync-i18n-docs: synced en docs: ${source} -> ${target} (removed ${removed} stale)`);
} else {
  console.log(`sync-i18n-docs: no en docs yet, created empty ${target}`);
}
