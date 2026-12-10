import { expect, it } from 'vitest';

import { formatAvailableQuantity } from './EligibilityPane';

it('formats the exact available quantity for the reader without rounding ledger digits', () => {
  expect(formatAvailableQuantity('12.000000', 'tr')).toBe('12');
  expect(formatAvailableQuantity('1234.500001', 'tr')).toBe('1.234,500001');
  expect(formatAvailableQuantity('9007199254740993.000001', 'tr')).toBe(
    '9.007.199.254.740.993,000001',
  );
  expect(formatAvailableQuantity('1234.500001', 'en')).toBe('1,234.500001');
});
