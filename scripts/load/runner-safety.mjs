import { lstat, mkdir, realpath } from 'node:fs/promises';
import { dirname, isAbsolute, join, relative, resolve, sep } from 'node:path';

const inside = (root, target) => {
  const path = relative(root, target);
  return (
    path !== '' &&
    path !== '..' &&
    !path.startsWith(`..${process.platform === 'win32' ? '\\' : '/'}`) &&
    !isAbsolute(path)
  );
};

const samePath = (left, right) =>
  process.platform === 'win32' ? left.toLowerCase() === right.toLowerCase() : left === right;

export async function validateOutputPath(output, reportRoot = resolve('test-results/load')) {
  const root = resolve(reportRoot);
  const file = resolve(output);
  if (!inside(root, file) || !file.endsWith('.json'))
    throw new Error('Aggregate reports must be JSON files under test-results/load.');

  await mkdir(root, { recursive: true });
  const physicalRoot = await realpath(root);
  if (!samePath(physicalRoot, root)) {
    throw new Error('Aggregate report path escapes the physical test-results/load directory.');
  }
  let parent = root;
  for (const part of relative(root, dirname(file)).split(sep).filter(Boolean)) {
    parent = join(parent, part);
    try {
      if ((await lstat(parent)).isSymbolicLink())
        throw new Error('Aggregate report path escapes the physical test-results/load directory.');
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
      await mkdir(parent);
    }
    const physicalParent = await realpath(parent);
    if (!inside(physicalRoot, physicalParent))
      throw new Error('Aggregate report path escapes the physical test-results/load directory.');
  }
  try {
    if ((await lstat(file)).isSymbolicLink())
      throw new Error('Aggregate report file must not be a symbolic link.');
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
  }
  return file;
}

export function k6TimeoutMs(mode) {
  if (mode === 'smoke') return 5 * 60_000;
  if (mode === 'load') return 46 * 60_000; // 30m setup + 12m schedule + 2m teardown + margin.
  throw new Error('Mode must be smoke or load.');
}
