import { expect, test } from 'vite-plus/test';
import { endingOf, refusal, type Folder } from './files';

const folder = { accepts: ['png', 'pdf'], limit: 100 * 1024 * 1024, scanned: true } as Folder;
const says = (name: string, size = 5, where = folder) => refusal({ name, size }, where);

test('the ending of a name is what comes after its last dot', () => {
  expect(['a.PDF', 'a.tar.gz', 'a', '.env', 'a.', 'a. b'].map(endingOf)).toEqual(['pdf', 'gz', '', '', '', '']);
});

test('a file that the server would refuse does not leave the browser', () => {
  expect(says('cover.PNG')).toBeUndefined();
  expect(says('setup.exe')).toBeTruthy();
  expect(says('setup.exe', 5, { ...folder, scanned: false })).not.toBe(says('setup.exe'));
  expect(says('a.pdf', 0)).toBeTruthy();
  expect(says('a.pdf', 100 * 1024 * 1024)).toBeUndefined();
  expect(says('a.pdf', 100 * 1024 * 1024 + 1)).toBeTruthy();
});
