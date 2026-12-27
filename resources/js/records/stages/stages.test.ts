import { describe, expect, it } from 'vite-plus/test';
import type { Card, Stage } from '../types';
import { arranged, flat, moved, steps } from './stages';

const stage = (id: string): Stage => ({ id, name: id, color: '', done: 0, total: 0, planned: 0 });
const ids = (list: { id: string }[]) => list.map(({ id }) => id).join('');

describe('stages', () => {
  it('moves one to another place', () => {
    expect(moved(['a', 'b', 'c'], 0, 2)).toEqual(['b', 'c', 'a']);
    expect(moved(['a', 'b', 'c'], 2, 0)).toEqual(['c', 'a', 'b']);
  });

  it('shows the order of the person, and one that someone else created meanwhile at the end', () => {
    const list = ['a', 'b', 'c'].map(stage);
    expect(ids(arranged(list))).toBe('abc');
    expect(ids(arranged(list, ['b', 'a']))).toBe('bac');
  });

  it('puts the parts of a card in its stage', () => {
    const card: Card = { id: 'a', title: '', cells: [], group: 'x', parts: [{ id: 'b', title: '', cells: [] }] };
    expect(flat([card]).map(({ id, group }) => `${id}${group}`)).toEqual(['ax', 'bx']);
  });

  it('follows the direction of the text with the arrows', () => {
    expect(['ArrowRight', 'ArrowLeft', 'ArrowDown', 'a'].map((key) => steps(key, false))).toEqual([1, -1, 1, 0]);
    expect(['ArrowRight', 'ArrowLeft', 'ArrowDown', 'a'].map((key) => steps(key, true))).toEqual([-1, 1, 1, 0]);
  });
});
