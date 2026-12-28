import { expect, test } from 'vite-plus/test';
import { strongPassword } from './vault';

test('a password that the system makes is long, and never the same', () => {
  const made = Array.from({ length: 200 }, strongPassword);
  expect(new Set(made).size).toBe(200);
  for (const password of made) {
    expect(password).toMatch(/^(?=.*[a-z])(?=.*[A-Z])(?=.*[2-9])(?=.*[-_!])[\x21-\x7e]{20}$/);
  }
});
