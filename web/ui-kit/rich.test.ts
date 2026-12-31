// @vitest-environment happy-dom
import { Editor } from '@tiptap/core';
import { expect, test } from 'vite-plus/test';
import { fontOf, inkOf, linkOf, sizeOf } from './rich';
import { EXTENSIONS } from './RichEditor';
import looks from './testdata/rich.json';

// The editor paints with a style, which the server drops.
const written = (content: string) => {
  const editor = new Editor({ extensions: EXTENSIONS, content });
  const html = editor.getHTML();
  editor.destroy(); // One that stays reads the page a moment later, when the test has none anymore.

  return html.replace(/ style="[^"]*"/g, '');
};

test('the editor opens a saved text without losing its looks', () => {
  expect(written(looks.saved)).toBe(looks.saved);
});

test('the editor keeps the blocks that a rich text may have', () => {
  const saved =
    '<h2>Title</h2><ul><li><p><strong>One</strong></p></li></ul><blockquote><p><em>Two</em></p></blockquote>';

  expect(written(saved)).toBe(saved);
});

test('a text from another program brings only looks that exist here', () => {
  expect(written(looks.pasted)).toBe(looks.kept);
  expect(fontOf('"Courier New", monospace')).toBe('courier');
  expect(fontOf('Comic Sans MS')).toBeNull();
  expect(sizeOf('11pt')).toBeNull();
  expect(sizeOf('2em')).toBeNull();
  expect(inkOf(looks.black)).toBeNull();
});

test.each([
  ['example.com/page', 'https://example.com/page'],
  ['http://example.com', 'http://example.com'],
  ['localhost:3000', 'https://localhost:3000'],
  ['ana@example.com', 'mailto:ana@example.com'],
  ['javascript:alert(1)', null],
  ['data:text/html,x', null],
  ['', null],
])('the link %s goes to %s', (typed, want) => expect(linkOf(typed)).toBe(want));
