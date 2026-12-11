import { describe, expect, it } from 'vitest';
import { classifyBrowserErrors, type BrowserError } from './hosted-error-evidence';

const response = (path: string, status: number, method = 'GET', preAuth = true): BrowserError => ({
  kind: 'response',
  path,
  status,
  method,
  preAuth,
});
const consoleError = (source: string, preAuth = true): BrowserError => ({
  kind: 'console',
  source,
  line: 0,
  column: 0,
  preAuth,
});

describe('hosted browser failure classification', () => {
  it('retains only the observed pre-auth session 401 and matching console as expected', () => {
    const errors = [response('/api/v1/session', 401), consoleError('/api/v1/session')];
    const result = classifyBrowserErrors(errors, false);
    expect(result.expected).toEqual(errors);
    expect(result.unexpected).toEqual([]);
  });

  it('fails a pre-auth session 500 even when the console emits nothing', () => {
    expect(classifyBrowserErrors([response('/api/v1/session', 500)], false).unexpected).toEqual([
      response('/api/v1/session', 500),
    ]);
  });

  it('does not excuse another 401, an unmatched console, or a page error', () => {
    const errors: BrowserError[] = [
      response('/api/v1/claims', 401),
      consoleError('/api/v1/session'),
      { kind: 'page', name: 'TypeError' },
    ];
    expect(classifyBrowserErrors(errors, false).unexpected).toEqual(errors);
  });

  it('exempts one login 429 only after a successful bounded retry', () => {
    const errors = [
      response('/api/v1/session/login', 429, 'POST'),
      consoleError('/api/v1/session/login'),
    ];
    expect(classifyBrowserErrors(errors, false).unexpected).toEqual(errors);
    expect(classifyBrowserErrors(errors, true).expected).toEqual(errors);
    expect(classifyBrowserErrors(errors, true).unexpected).toEqual([]);
  });

  it('keeps a financial catalog 403 as an unexpected failure', () => {
    const denied = response('/api/v1/service-definitions/:id', 403, 'GET', false);
    expect(classifyBrowserErrors([denied], false).unexpected).toEqual([denied]);
  });

  it('accepts only the exact validated empty electronic-number response and matching console', () => {
    const missing: BrowserError = {
      ...response('/api/v1/invoices/:id/electronic-number', 404, 'GET', false),
      problemCode: 'ELECTRONIC_NUMBER_NOT_FOUND',
    };
    const console = consoleError('/api/v1/invoices/:id/electronic-number', false);
    expect(classifyBrowserErrors([missing, console], false).unexpected).toEqual([]);
    expect(classifyBrowserErrors([missing, console, console], false).unexpected).toEqual([console]);
  });

  it('keeps wrong codes, endpoints, methods, auth phase, and unrelated 404s unexpected', () => {
    const path = '/api/v1/invoices/:id/electronic-number';
    const errors: BrowserError[] = [
      response(path, 404, 'GET', false),
      { ...response(path, 404, 'GET', false), problemCode: 'INVOICE_NOT_FOUND' },
      {
        ...response('/api/v1/invoices/:id', 404, 'GET', false),
        problemCode: 'ELECTRONIC_NUMBER_NOT_FOUND',
      },
      { ...response(path, 404, 'POST', false), problemCode: 'ELECTRONIC_NUMBER_NOT_FOUND' },
      { ...response(path, 404, 'GET', true), problemCode: 'ELECTRONIC_NUMBER_NOT_FOUND' },
      consoleError(path, false),
    ];
    expect(classifyBrowserErrors(errors, false).unexpected).toEqual(errors);
  });
});
