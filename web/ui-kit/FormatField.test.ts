import { expect, test } from 'vite-plus/test';
import { caretAfter } from './FormatField';

test('the caret stays after the same character when the marks move', () => {
  expect(caretAfter('11.2', '11.222.333')).toBe(4);
  expect(caretAfter('11222', '11.222.333')).toBe(6);
  expect(caretAfter('', '11.222')).toBe(0);
  expect(caretAfter('11.222', '11.2')).toBe(4);
});
