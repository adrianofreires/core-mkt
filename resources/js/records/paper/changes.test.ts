// @vitest-environment happy-dom
import { expect, test } from 'vite-plus/test';
import { changesOf } from './changes';

const FIELDS = [{ name: 'values.fine', text: 'Fine', group: '' }];

test('says what changed, under the clause where it did', () => {
  expect(
    changesOf(
      '<p data-clause="1">Services</p><p>Same</p><p data-clause="1">Payment</p><p>A fine of 2% a month.</p>',
      '<p data-clause="1">Services</p><p>Same</p><p data-clause="1">Payment</p><p>A fine of <span data-field="values.fine"></span> a month.</p><p>New</p>',
      FIELDS,
    ),
  ).toEqual([
    {
      under: 'Payment',
      parts: [
        { text: 'A fine of ', is: 'same' },
        { text: '2% ', is: 'out' },
        { text: '[Fine] ', is: 'in' },
        { text: 'a month.', is: 'same' },
      ],
    },
    { under: 'Payment', parts: [{ text: 'New', is: 'in' }] },
  ]);
});

test('says nothing of a text that is the same', () => {
  expect(changesOf('<p>One</p><hr>', '<p>One</p><hr>', FIELDS)).toEqual([]);
});
