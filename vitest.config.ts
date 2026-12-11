import { defineConfig } from 'vitest/config';

const projectTimeouts = { testTimeout: 30_000, hookTimeout: 30_000 };

// One Vitest run for the whole workspace. Packages with React components run in jsdom;
// pure TypeScript packages run in node. Each project keeps its own setup file.
export default defineConfig({
  test: {
    // The workspace includes large jsdom workflows. Bound concurrent workers so
    // a normal local run does not start one memory-heavy process per CPU core.
    maxWorkers: 2,
    testTimeout: 30_000,
    hookTimeout: 30_000,
    projects: [
      {
        test: {
          ...projectTimeouts,
          name: 'hosted-evidence',
          root: 'tests/e2e',
          environment: 'node',
          include: ['hosted-error-evidence.test.ts', 'candidate-preview.test.ts'],
        },
      },
      {
        test: {
          ...projectTimeouts,
          name: 'api-client',
          root: 'web/packages/api-client',
          environment: 'node',
          include: ['src/**/*.test.ts'],
        },
      },
      {
        test: {
          ...projectTimeouts,
          name: 'theme',
          root: 'web/packages/config',
          environment: 'node',
          include: ['*.test.ts'],
        },
      },
      {
        test: {
          ...projectTimeouts,
          name: 'i18n',
          root: 'web/packages/i18n',
          environment: 'node',
          include: ['src/**/*.test.ts'],
        },
      },
      {
        test: {
          ...projectTimeouts,
          name: 'auth',
          root: 'web/packages/auth',
          environment: 'jsdom',
          include: ['src/**/*.test.{ts,tsx}'],
          setupFiles: ['../config/vitest.setup.ts'],
        },
      },
      {
        test: {
          ...projectTimeouts,
          name: 'ui',
          root: 'web/packages/ui',
          environment: 'jsdom',
          include: ['src/**/*.test.{ts,tsx}'],
          setupFiles: ['../config/vitest.setup.ts'],
        },
      },
      {
        test: {
          ...projectTimeouts,
          name: 'backoffice',
          root: 'web/apps/backoffice',
          environment: 'jsdom',
          include: ['src/**/*.test.{ts,tsx}'],
          setupFiles: ['../../packages/config/vitest.setup.ts'],
        },
      },
      {
        test: {
          ...projectTimeouts,
          name: 'provider',
          root: 'web/apps/provider',
          environment: 'jsdom',
          include: ['src/**/*.test.{ts,tsx}'],
          setupFiles: ['../../packages/config/vitest.setup.ts'],
        },
      },
      {
        test: {
          ...projectTimeouts,
          name: 'member',
          root: 'web/apps/member',
          environment: 'jsdom',
          include: ['src/**/*.test.{ts,tsx}'],
          setupFiles: ['../../packages/config/vitest.setup.ts'],
        },
      },
    ],
  },
});
