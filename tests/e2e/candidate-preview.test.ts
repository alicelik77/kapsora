import { createHash } from 'node:crypto';
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve, sep } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import {
  loadCandidatePreview,
  previewDecision,
  preservedDocumentHeaders,
  samePhysicalPath,
} from './candidate-preview';

const origin = 'https://bioindex.net';
const version = 'test-preview-rc1';
const detailId = '00000000-0000-4000-8000-000000000001';
const roots: string[] = [];
const hash = (bytes: Buffer) => createHash('sha256').update(bytes).digest('hex');

function fixture() {
  const workspace = mkdtempSync(join(tmpdir(), 'kapsora-preview-'));
  roots.push(workspace);
  const release = join(workspace, 'dist', 'celikpanel', version);
  const files = new Map([
    ['web/backoffice/index.html', Buffer.from('<html>candidate backoffice</html>')],
    ['web/provider/index.html', Buffer.from('<html>candidate provider</html>')],
    ['web/member/index.html', Buffer.from('<html>candidate member</html>')],
    ['web/backoffice/assets/index-CANDIDATE.js', Buffer.from('export const preview = true;')],
  ]);
  for (const [path, bytes] of files) {
    const target = join(release, ...path.split('/'));
    mkdirSync(dirname(target), { recursive: true });
    writeFileSync(target, bytes);
  }
  const manifest = {
    kind: 'celikpanel-single-binary',
    version,
    source: { sourceSha256: 'a'.repeat(64) },
    build: {
      apiMock: 'false',
      basePaths: { backoffice: '/', provider: '/portal/', member: '/uye/' },
    },
    web: [...files].map(([path, bytes]) => ({ path, bytes: bytes.length, sha256: hash(bytes) })),
  };
  const manifestPath = join(release, 'manifest.json');
  writeFileSync(manifestPath, JSON.stringify(manifest));
  return { workspace, release, manifestPath, manifest };
}

afterEach(() => {
  for (const root of roots.splice(0)) {
    const absolute = resolve(root);
    if (!absolute.startsWith(`${resolve(tmpdir())}${sep}kapsora-preview-`))
      throw new Error('refusing to clean unexpected preview fixture');
    rmSync(absolute, { recursive: true, force: true });
  }
});

describe('candidate preview boundary', () => {
  it('loads only hash-verified inventory and selected document and asset routes', () => {
    const f = fixture();
    const candidate = loadCandidatePreview(f.manifestPath, version, f.workspace);
    expect(candidate.version).toBe(version);
    expect(candidate.manifestSha256).toMatch(/^[a-f0-9]{64}$/);
    expect(previewDecision(candidate, `${origin}/claims?status=SETTLED`, 'GET', origin).kind).toBe(
      'document',
    );
    expect(
      previewDecision(candidate, `${origin}/assets/index-CANDIDATE.js`, 'GET', origin).kind,
    ).toBe('asset');
    expect(previewDecision(candidate, `${origin}/portal/billing`, 'GET', origin).kind).toBe(
      'document',
    );
    expect(previewDecision(candidate, `${origin}/uye/`, 'GET', origin).kind).toBe('document');
    for (const path of [
      `/claims/${detailId}`,
      `/billing/batches/${detailId}`,
      `/billing/settlements/${detailId}`,
      `/billing/reimbursements/${detailId}`,
      `/portal/claims/${detailId}`,
    ])
      expect(previewDecision(candidate, `${origin}${path}?view=mine`, 'GET', origin).kind).toBe(
        'document',
      );
  });

  it('never serves API, auth, unsafe, external, unlisted, queried static, or non-GET requests', () => {
    const f = fixture();
    const candidate = loadCandidatePreview(f.manifestPath, version, f.workspace);
    for (const path of [
      '/api/v1/claims',
      '/api/v1/session',
      '/api/v1/documents/id/bytes',
      '/health/ready',
      '/health',
      '/auth/login',
    ])
      expect(previewDecision(candidate, `${origin}${path}`, 'GET', origin).kind).toBe(
        'passthrough',
      );
    for (const url of [
      'https://bioindex.net.evil/claims',
      `${origin}/%2e%2e/claims`,
      `${origin}/assets/%2e%2e/index-CANDIDATE.js`,
      `${origin}/claims\\other`,
      `${origin}/assets/unlisted.js`,
      `${origin}/assets/index-CANDIDATE.js?v=1`,
      `${origin}/billing/reconciliation`,
      `${origin}/claims/00000000-0000-4000-000000000001`,
      `${origin}/claims/${detailId}x`,
      `${origin}/billing/batches/${detailId}/edit`,
    ])
      expect(previewDecision(candidate, url, 'GET', origin).kind).toBe('blocked');
    expect(previewDecision(candidate, `${origin}/claims`, 'POST', origin).kind).not.toBe(
      'document',
    );
  });

  it('rejects tampered payload, wrong version, and traversal inventory', () => {
    const f = fixture();
    writeFileSync(join(f.release, 'web/backoffice/assets/index-CANDIDATE.js'), 'tampered');
    expect(() => loadCandidatePreview(f.manifestPath, version, f.workspace)).toThrow(
      /does not match manifest/,
    );
    writeFileSync(
      join(f.release, 'web/backoffice/assets/index-CANDIDATE.js'),
      'export const preview = true;',
    );
    expect(() => loadCandidatePreview(f.manifestPath, 'other-version', f.workspace)).toThrow();
    const manifest = JSON.parse(readFileSync(f.manifestPath, 'utf8'));
    manifest.web[0].path = 'web/backoffice/../../outside.html';
    writeFileSync(f.manifestPath, JSON.stringify(manifest));
    expect(() => loadCandidatePreview(f.manifestPath, version, f.workspace)).toThrow(
      /inventory entry invalid/,
    );
  });

  it('preserves security headers without stale body metadata or cookies', () => {
    expect(
      preservedDocumentHeaders({
        'content-security-policy': "default-src 'self'",
        'content-encoding': 'gzip',
        'content-length': '999',
        etag: 'old',
        'set-cookie': 'secret',
      }),
    ).toEqual({
      'content-type': 'text/html; charset=utf-8',
      'cache-control': 'no-store',
      'content-security-policy': "default-src 'self'",
    });
  });

  it('folds path case on Windows only', () => {
    expect(samePhysicalPath('/Release/Web', '/release/web', 'linux')).toBe(false);
    expect(samePhysicalPath('C:\\Release\\Web', 'c:\\release\\web', 'win32')).toBe(true);
  });
});
