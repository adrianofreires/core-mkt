import { expect, test } from 'vite-plus/test';
import cases from '../../internal/core/i18n/testdata/conformance.json';
import { formatMessage, type MessageValues } from './i18n';

// The server runs the same cases in internal/core/i18n/i18n_test.go.
test.each(cases)('$locale $message', ({ locale, message, values, want }) => {
  expect(formatMessage(locale, message, values as unknown as MessageValues)).toBe(want);
});
