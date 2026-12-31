import { describe, expect, it } from 'vite-plus/test';
import { menuOf } from './menu';
import type { Works } from './works';

const kind = (path: string, group: Works['group'], waiting?: number): Works => ({
  path,
  texts: 'x.',
  holds: false,
  group,
  waiting,
});
const all = [
  kind('/portal/approvals', 'answers', 2),
  kind('/portal/projects', 'work'),
  kind('/portal/tasks', 'work'),
  kind('/portal/contracts', 'money'),
];
const pathsOf = (works: Works[], areas: string[]) =>
  menuOf(works, areas).map(({ items }) => items.map(({ href }) => href));

describe('menuOf', () => {
  it('keeps what waits for the person out of the groups', () => {
    expect(pathsOf(all, ['company', 'brand', 'accesses'])).toEqual([
      ['/portal'],
      ['/portal/approvals'],
      ['/portal/projects', '/portal/tasks'],
      ['/portal/contracts'],
      ['/portal/company', '/portal/brand', '/portal/accesses'],
    ]);
    expect(menuOf(all, [])[1]?.items[0]?.count).toBe(2);
  });

  it('has nothing of what the person does not reach', () => {
    expect(pathsOf([], []).flat()).toEqual(['/portal']);
  });
});
