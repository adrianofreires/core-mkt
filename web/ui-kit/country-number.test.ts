import { expect, test } from 'vite-plus/test';
import { checkNumber, restoreNumber, writeNumber, type Format } from './country-number';
import file from './testdata/formats.json';

const formats = file.formats as Record<string, Format>;

// sdk/country_test.go has the same cases.
test.each(file.cases)('a number: $why', ({ format, text, write, check, restore }) => {
  const of = formats[format];
  expect(writeNumber(of, text)).toBe(write);
  expect(checkNumber(of, text) ?? '').toBe(check);
  expect(restoreNumber(of, text) ?? '').toBe(restore);
});
