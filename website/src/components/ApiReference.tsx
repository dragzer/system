import {useEffect, useMemo, useState} from 'react';
import useBaseUrl from '@docusaurus/useBaseUrl';
import styles from './ApiReference.module.css';

type Operation = {
  operationId?: string;
  tags?: string[];
  summary?: string;
  description?: string;
  security?: unknown[];
  responses?: Record<string, {description?: string}>;
};

type Spec = {
  info?: {title?: string; version?: string; description?: string};
  paths: Record<string, Record<string, Operation>>;
};

type Edition = 'full' | 'standard' | 'core';

type Entry = {
  method: string;
  path: string;
  tag: string;
  operation: Operation;
};

const EDITIONS: {id: Edition; label: string; hint: string}[] = [
  {id: 'full', label: 'Full', hint: 'system + notice + member'},
  {id: 'standard', label: 'Standard', hint: 'system + notice'},
  {id: 'core', label: 'Core', hint: '仅核心 system'},
];

const METHODS = ['get', 'post', 'put', 'patch', 'delete', 'head', 'options'];

function collectEntries(spec: Spec | null): Entry[] {
  if (!spec?.paths) {
    return [];
  }
  const entries: Entry[] = [];
  for (const [path, item] of Object.entries(spec.paths)) {
    for (const method of METHODS) {
      const operation = item?.[method];
      if (!operation) {
        continue;
      }
      entries.push({
        method: method.toUpperCase(),
        path,
        tag: operation.tags?.[0] ?? 'core',
        operation,
      });
    }
  }
  return entries.sort((a, b) => a.tag.localeCompare(b.tag) || a.path.localeCompare(b.path) || a.method.localeCompare(b.method));
}

export default function ApiReference() {
  const [edition, setEdition] = useState<Edition>('full');
  const [spec, setSpec] = useState<Spec | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [query, setQuery] = useState('');

  const specUrls: Record<Edition, string> = {
    full: useBaseUrl('/openapi/full.json'),
    standard: useBaseUrl('/openapi/standard.json'),
    core: useBaseUrl('/openapi/core.json'),
  };

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    fetch(specUrls[edition])
      .then((res) => {
        if (!res.ok) {
          throw new Error(`HTTP ${res.status}`);
        }
        return res.json() as Promise<Spec>;
      })
      .then((data) => {
        if (!cancelled) {
          setSpec(data);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : String(err));
          setSpec(null);
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [edition, specUrls]);

  const entries = useMemo(() => collectEntries(spec), [spec]);
  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    if (!needle) {
      return entries;
    }
    return entries.filter(
      (e) =>
        e.path.toLowerCase().includes(needle) ||
        e.method.toLowerCase().includes(needle) ||
        e.tag.toLowerCase().includes(needle) ||
        (e.operation.operationId ?? '').toLowerCase().includes(needle) ||
        (e.operation.summary ?? '').toLowerCase().includes(needle),
    );
  }, [entries, query]);
  const groups = useMemo(() => {
    const map = new Map<string, Entry[]>();
    for (const entry of filtered) {
      const list = map.get(entry.tag) ?? [];
      list.push(entry);
      map.set(entry.tag, list);
    }
    return [...map.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  }, [filtered]);

  return (
    <div className={styles.reference}>
      <div className={styles.toolbar}>
        <div className={styles.editions} role="tablist" aria-label="Edition">
          {EDITIONS.map((item) => (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={edition === item.id}
              title={item.hint}
              className={edition === item.id ? `${styles.edition} ${styles.editionActive}` : styles.edition}
              onClick={() => setEdition(item.id)}>
              {item.label}
            </button>
          ))}
        </div>
        <div className={styles.actions}>
          <input
            className={styles.search}
            type="search"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="筛选路径、方法、标签…"
            aria-label="筛选接口"
          />
          <a className={styles.download} href={specUrls[edition]} download>
            下载 {edition}.json
          </a>
        </div>
      </div>

      <p className={styles.meta}>
        {loading
          ? '正在加载 OpenAPI 规范…'
          : error
            ? `加载失败：${error}`
            : `${spec?.info?.title ?? 'dragz admin api'} · ${edition} edition · ${entries.length} 个操作${query ? ` · 匹配 ${filtered.length} 个` : ''}`}
      </p>

      {error && (
        <p className={styles.error}>
          无法读取 {specUrls[edition]}。请在 website 目录执行 <code>pnpm build</code> 或先运行{' '}
          <code>node scripts/sync-assets.mjs</code>。
        </p>
      )}

      {!loading &&
        !error &&
        groups.map(([tag, items]) => (
          <section key={tag} className={styles.group}>
            <h2 className={styles.groupTitle}>
              {tag} <span className={styles.count}>{items.length}</span>
            </h2>
            <div className={styles.rows}>
              {items.map((entry) => (
                <article key={`${entry.method} ${entry.path}`} className={styles.row}>
                  <div className={styles.rowHead}>
                    <span className={`${styles.method} ${styles[entry.method.toLowerCase()] ?? ''}`}>{entry.method}</span>
                    <code className={styles.path}>{entry.path}</code>
                  </div>
                  <div className={styles.rowMeta}>
                    {entry.operation.summary && <span>{entry.operation.summary}</span>}
                    {entry.operation.operationId && <code className={styles.opId}>{entry.operation.operationId}</code>}
                    {Array.isArray(entry.operation.security) && entry.operation.security.length > 0 && (
                      <span className={styles.auth}>Bearer 鉴权</span>
                    )}
                  </div>
                </article>
              ))}
            </div>
          </section>
        ))}

      {!loading && !error && groups.length === 0 && <p className={styles.meta}>没有匹配的接口。</p>}
    </div>
  );
}
