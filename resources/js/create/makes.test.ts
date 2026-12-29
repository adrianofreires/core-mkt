import { describe, expect, it } from 'vite-plus/test';
import { addressOf, type Make } from './makes';

const task: Make = { path: '/app/projects-tasks', label: '', icon: 'list-checks', inline: true, ofClient: true };
const project: Make = { ...task, path: '/app/projects', inline: false };
const client = { id: 'c1', name: 'Aurora' };

describe('addressOf', () => {
  it('opens the form of each kind', () => {
    expect(addressOf(task)).toBe('/app/projects-tasks?new=1');
    expect(addressOf(project)).toBe('/app/projects/new');
  });

  it('begins with the client of the page', () => {
    expect(addressOf(task, client)).toBe('/app/clients/c1/projects-tasks?new=1');
    expect(addressOf(project, client)).toBe('/app/projects/new?client=c1');
  });

  it('leaves the client out of what has none', () => {
    expect(addressOf({ ...project, ofClient: false }, client)).toBe('/app/projects/new');
  });
});
