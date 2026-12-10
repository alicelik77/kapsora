import { createHash } from 'node:crypto';
import { lstatSync, readFileSync, realpathSync } from 'node:fs';
import { basename, dirname, isAbsolute, join, relative, resolve, sep } from 'node:path';

export type PreviewFile = { path: string; sha256: string; bytes: Buffer; contentType: string };
export type CandidatePreview = {
  version: string;
  manifestSha256: string;
  sourceSha256: string;
  files: Map<string, PreviewFile>;
  documents: Map<string, PreviewFile>;
};
export type PreviewDecision =
  | { kind: 'document'; file: PreviewFile }
  | { kind: 'asset'; file: PreviewFile }
  | { kind: 'passthrough'; reason: string }
  | { kind: 'blocked'; reason: string };

const versionPattern = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;
const shaPattern = /^[a-f0-9]{64}$/;
const payloadPattern =
  /^web\/(backoffice|provider|member)\/(index\.html|manifest\.webmanifest|assets\/[A-Za-z0-9._-]+\.(?:js|css|png|svg|woff2?))$/;
const uuid = '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}';
const documentPaths: Array<[RegExp, string]> = [
  [/^\/claims$/, 'backoffice'],
  [new RegExp(`^/claims/${uuid}$`, 'i'), 'backoffice'],
  [/^\/worklist$/, 'backoffice'],
  [/^\/billing\/(?:settlements|reimbursements|batches)$/, 'backoffice'],
  [new RegExp(`^/billing/(?:settlements|reimbursements|batches)/${uuid}$`, 'i'), 'backoffice'],
  [/^\/portal\/billing$/, 'provider'],
  [/^\/portal\/claims$/, 'provider'],
  [new RegExp(`^/portal/claims/${uuid}$`, 'i'), 'provider'],
  [/^\/uye\/$/, 'member'],
  [/^\/uye\/reimbursements$/, 'member'],
];

function sha256(bytes: Buffer) {
  return createHash('sha256').update(bytes).digest('hex');
}

export function samePhysicalPath(left: string, right: string, platform = process.platform) {
  return platform === 'win32' ? left.toLowerCase() === right.toLowerCase() : left === right;
}

function inside(parent: string, child: string) {
  const normalizedParent = process.platform === 'win32' ? parent.toLowerCase() : parent;
  const normalizedChild = process.platform === 'win32' ? child.toLowerCase() : child;
  const rel = relative(normalizedParent, normalizedChild);
  return rel !== '' && rel !== '..' && !rel.startsWith(`..${sep}`) && !isAbsolute(rel);
}

function checkedFile(
  releaseDir: string,
  path: string,
  expectedBytes?: number,
  expectedHash?: string,
) {
  const file = resolve(releaseDir, ...path.split('/'));
  if (!inside(releaseDir, file)) throw new Error('candidate file escapes release');
  const physical = realpathSync.native(file);
  if (!samePhysicalPath(physical, file)) throw new Error('candidate file is redirected');
  let parent = dirname(file);
  while (inside(releaseDir, parent)) {
    if (lstatSync(parent).isSymbolicLink()) throw new Error('candidate directory is redirected');
    parent = dirname(parent);
  }
  if (!lstatSync(file).isFile()) throw new Error('candidate payload is not a file');
  const bytes = readFileSync(file);
  if (
    (expectedBytes !== undefined && bytes.length !== expectedBytes) ||
    (expectedHash !== undefined && sha256(bytes) !== expectedHash)
  )
    throw new Error('candidate payload does not match manifest');
  return bytes;
}

function mime(path: string) {
  if (path.endsWith('.html')) return 'text/html; charset=utf-8';
  if (path.endsWith('.js')) return 'text/javascript; charset=utf-8';
  if (path.endsWith('.css')) return 'text/css; charset=utf-8';
  if (path.endsWith('.webmanifest')) return 'application/manifest+json';
  if (path.endsWith('.svg')) return 'image/svg+xml';
  if (path.endsWith('.png')) return 'image/png';
  if (path.endsWith('.woff2')) return 'font/woff2';
  return 'font/woff';
}

export function loadCandidatePreview(
  manifestPath: string,
  expectedVersion: string,
  workspace: string,
): CandidatePreview {
  if (!versionPattern.test(expectedVersion) || expectedVersion === '.' || expectedVersion === '..')
    throw new Error('invalid candidate version');
  const releaseRoot = resolve(workspace, 'dist', 'celikpanel');
  const releaseDir = resolve(releaseRoot, expectedVersion);
  if (!inside(releaseRoot, releaseDir) || lstatSync(releaseDir).isSymbolicLink())
    throw new Error('invalid candidate release directory');
  if (!samePhysicalPath(realpathSync.native(releaseDir), releaseDir))
    throw new Error('candidate release directory is redirected');
  const selected = resolve(manifestPath);
  if (
    !samePhysicalPath(selected, join(releaseDir, 'manifest.json')) ||
    basename(selected).toLowerCase() !== 'manifest.json'
  )
    throw new Error('manifest path does not identify selected candidate');
  const manifestBytes = checkedFile(releaseDir, 'manifest.json');
  const manifest = JSON.parse(manifestBytes.toString('utf8')) as Record<string, unknown>;
  if (manifest.kind !== 'celikpanel-single-binary' || manifest.version !== expectedVersion)
    throw new Error('candidate manifest identity mismatch');
  const build = manifest.build as Record<string, unknown> | undefined;
  const basePaths = build?.basePaths as Record<string, unknown> | undefined;
  if (
    build?.apiMock !== 'false' ||
    basePaths?.backoffice !== '/' ||
    basePaths?.provider !== '/portal/' ||
    basePaths?.member !== '/uye/'
  )
    throw new Error('candidate web build contract mismatch');
  const source = manifest.source as Record<string, unknown> | undefined;
  if (typeof source?.sourceSha256 !== 'string' || !shaPattern.test(source.sourceSha256))
    throw new Error('candidate source hash absent');
  if (!Array.isArray(manifest.web)) throw new Error('candidate web inventory absent');
  const files = new Map<string, PreviewFile>();
  const documents = new Map<string, PreviewFile>();
  for (const entry of manifest.web as Array<Record<string, unknown>>) {
    if (
      typeof entry.path !== 'string' ||
      !payloadPattern.test(entry.path) ||
      typeof entry.bytes !== 'number' ||
      !Number.isSafeInteger(entry.bytes) ||
      entry.bytes < 0 ||
      typeof entry.sha256 !== 'string' ||
      !shaPattern.test(entry.sha256)
    )
      throw new Error('candidate web inventory entry invalid');
    const bytes = checkedFile(releaseDir, entry.path, entry.bytes, entry.sha256);
    const file = { path: entry.path, sha256: entry.sha256, bytes, contentType: mime(entry.path) };
    const parts = entry.path.split('/');
    const app = parts[1]!;
    const tail = parts.slice(2).join('/');
    if (tail === 'index.html') {
      if (documents.has(app)) throw new Error('duplicate candidate document');
      documents.set(app, file);
    } else {
      const path = `${app === 'backoffice' ? '' : app === 'provider' ? '/portal' : '/uye'}/${tail}`;
      if (files.has(path)) throw new Error('duplicate candidate static path');
      files.set(path, file);
    }
  }
  if (!['backoffice', 'provider', 'member'].every((app) => documents.has(app)))
    throw new Error('candidate app document missing');
  return {
    version: expectedVersion,
    manifestSha256: sha256(manifestBytes),
    sourceSha256: source.sourceSha256,
    files,
    documents,
  };
}

export function previewDecision(
  preview: CandidatePreview,
  rawUrl: string,
  method: string,
  origin: string,
): PreviewDecision {
  let url: URL;
  try {
    url = new URL(rawUrl);
  } catch {
    return { kind: 'blocked', reason: 'malformed URL' };
  }
  if (url.origin !== origin) return { kind: 'blocked', reason: 'external origin' };
  const rawPath = rawUrl.match(/^[a-z]+:\/\/[^/?#]+([^?#]*)/i)?.[1] ?? '';
  if (rawPath.startsWith('/api/') || rawPath === '/health' || rawPath.startsWith('/health/'))
    return { kind: 'passthrough', reason: 'backend route' };
  if (
    rawPath.includes('%') ||
    rawPath.includes('\\') ||
    rawPath.includes('//') ||
    rawPath.split('/').some((part) => part === '.' || part === '..')
  )
    return { kind: 'blocked', reason: 'unsafe path' };
  if (method !== 'GET') return { kind: 'passthrough', reason: 'non-GET' };
  if (url.pathname.startsWith('/auth/') || url.pathname === '/')
    return { kind: 'passthrough', reason: 'active login document' };
  const asset = preview.files.get(url.pathname);
  if (asset)
    return url.search
      ? { kind: 'blocked', reason: 'unapproved static query' }
      : { kind: 'asset', file: asset };
  if (
    url.pathname.startsWith('/assets/') ||
    url.pathname.startsWith('/portal/assets/') ||
    url.pathname.startsWith('/uye/assets/')
  )
    return { kind: 'blocked', reason: 'unlisted static asset' };
  const app = documentPaths.find(([pattern]) => pattern.test(url.pathname))?.[1];
  if (app) return { kind: 'document', file: preview.documents.get(app)! };
  return { kind: 'blocked', reason: 'unlisted document route' };
}

export function preservedDocumentHeaders(active: Record<string, string>) {
  const headers: Record<string, string> = {
    'content-type': 'text/html; charset=utf-8',
    'cache-control': 'no-store',
  };
  for (const key of [
    'content-security-policy',
    'referrer-policy',
    'x-content-type-options',
    'x-frame-options',
    'permissions-policy',
    'strict-transport-security',
    'cross-origin-opener-policy',
    'cross-origin-resource-policy',
    'cross-origin-embedder-policy',
  ]) {
    if (active[key]) headers[key] = active[key];
  }
  return headers;
}
