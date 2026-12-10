export type BrowserError =
  | { kind: 'console'; source: string; line: number; column: number; preAuth: boolean }
  | { kind: 'page'; name: string }
  | {
      kind: 'response';
      method: string;
      path: string;
      status: number;
      preAuth: boolean;
      problemCode?: string;
    };

export function isMissingElectronicNumber(error: BrowserError): boolean {
  return (
    error.kind === 'response' &&
    !error.preAuth &&
    error.method === 'GET' &&
    error.path === '/api/v1/invoices/:id/electronic-number' &&
    error.status === 404 &&
    error.problemCode === 'ELECTRONIC_NUMBER_NOT_FOUND'
  );
}

export function classifyBrowserErrors(errors: BrowserError[], recoveredLogin429: boolean) {
  const bootstrap401 = errors.some(
    (error) =>
      error.kind === 'response' &&
      error.preAuth &&
      error.method === 'GET' &&
      error.path === '/api/v1/session' &&
      error.status === 401,
  );
  const login429 =
    recoveredLogin429 &&
    errors.some(
      (error) =>
        error.kind === 'response' &&
        error.preAuth &&
        error.method === 'POST' &&
        error.path === '/api/v1/session/login' &&
        error.status === 429,
    );
  let bootstrapResponseSeen = false;
  let bootstrapConsoleSeen = false;
  let loginResponseSeen = false;
  let loginConsoleSeen = false;
  const electronicNumberResponses = errors.filter(isMissingElectronicNumber).length;
  let electronicNumberConsoleSeen = 0;
  const expected: BrowserError[] = [];
  const unexpected: BrowserError[] = [];
  for (const error of errors) {
    const expectedBootstrapResponse =
      error.kind === 'response' &&
      error.preAuth &&
      error.method === 'GET' &&
      error.path === '/api/v1/session' &&
      error.status === 401 &&
      !bootstrapResponseSeen;
    const expectedLoginResponse =
      error.kind === 'response' &&
      login429 &&
      error.preAuth &&
      error.method === 'POST' &&
      error.path === '/api/v1/session/login' &&
      error.status === 429 &&
      !loginResponseSeen;
    const expectedBootstrapConsole =
      error.kind === 'console' &&
      bootstrap401 &&
      error.preAuth &&
      error.source === '/api/v1/session' &&
      !bootstrapConsoleSeen;
    const expectedLoginConsole =
      error.kind === 'console' &&
      login429 &&
      error.preAuth &&
      error.source === '/api/v1/session/login' &&
      !loginConsoleSeen;
    const expectedElectronicNumberResponse = isMissingElectronicNumber(error);
    const expectedElectronicNumberConsole =
      error.kind === 'console' &&
      !error.preAuth &&
      error.source === '/api/v1/invoices/:id/electronic-number' &&
      electronicNumberConsoleSeen < electronicNumberResponses;
    if (expectedBootstrapResponse) bootstrapResponseSeen = true;
    if (expectedLoginResponse) loginResponseSeen = true;
    if (expectedBootstrapConsole) bootstrapConsoleSeen = true;
    if (expectedLoginConsole) loginConsoleSeen = true;
    if (expectedElectronicNumberConsole) electronicNumberConsoleSeen++;
    (expectedBootstrapResponse ||
    expectedLoginResponse ||
    expectedBootstrapConsole ||
    expectedLoginConsole ||
    expectedElectronicNumberResponse ||
    expectedElectronicNumberConsole
      ? expected
      : unexpected
    ).push(error);
  }
  return { expected, unexpected };
}
