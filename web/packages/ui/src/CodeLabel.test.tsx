import { initI18n } from '@kapsora/i18n';
import { render, screen } from '@testing-library/react';
import { beforeAll, describe, expect, it } from 'vitest';

import { CodeLabel } from './CodeLabel';

beforeAll(() => {
  initI18n('tr');
});

describe('CodeLabel', () => {
  it('shows the words for a known code', () => {
    render(<CodeLabel vocabulary="decisionReasons" code="AUTO_APPROVED" />);
    expect(screen.getByText('Otomatik onay')).toBeInTheDocument();
    expect(screen.queryByText('AUTO_APPROVED')).toBeNull();
  });

  it('falls back to the code itself, in monospace, for a code it has no words for', () => {
    render(<CodeLabel vocabulary="documentTypes" code="TENANT_SPECIFIC_FORM" />);
    const code = screen.getByText('TENANT_SPECIFIC_FORM');
    expect(code.tagName).toBe('CODE');
    expect(code.className).toContain('font-mono');
  });

  it('shows a dash when there is no code', () => {
    render(<CodeLabel vocabulary="reportTypes" code={null} />);
    expect(screen.getByText('—')).toBeInTheDocument();
  });
});
