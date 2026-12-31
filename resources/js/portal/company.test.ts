import { describe, expect, it } from 'vite-plus/test';
import { changesOf, labelsOf } from './company';

describe('changesOf', () => {
  it('has only what somebody changed', () => {
    expect(changesOf({ name: 'Aurora', phone: '1' }, { name: 'Aurora ', phone: '' })).toEqual({ phone: '' });
    expect(changesOf({ c_1: ['a'], c_2: [] }, { c_1: ['a'], c_2: ['b'] })).toEqual({ c_2: ['b'] });
  });
});

it('leaves out a field that is gone', () => {
  expect(labelsOf(['c_1', 'c_2'], [{ name: 'c_2', title: 'Hours', cell: { kind: 'none' } }])).toEqual(['Hours']);
});
