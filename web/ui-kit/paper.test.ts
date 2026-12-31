// @vitest-environment happy-dom
import { Editor } from '@tiptap/core';
import { afterEach, expect, test } from 'vite-plus/test';
import { insertField, paperExtensions } from './PaperEditor';
import { isEmptyField, leftBraces, numberBlocks, paperFields } from './paper';
import told from './testdata/paper.json';

const setting = { current: { numbers: 'words' as const, clause: 'Clause {number}', nameOf: String } };
let editors: Editor[] = [];
const write = (content: string) => {
  const editor = new Editor({ extensions: paperExtensions(setting), content });
  editors.push(editor);

  return editor;
};

// An editor that stays reads the page a moment later, when the test has none anymore.
afterEach(() => {
  editors.forEach((editor) => editor.destroy());
  editors = [];
});

test.each(told.cases)('the browser numbers clauses as the PDF does: $about', (one) => {
  for (const numbers of ['words', 'plain', 'none'] as const) {
    expect(numberBlocks(one.blocks, numbers, told.clause)).toEqual(one[numbers]);
  }
});

test('the editor opens a saved text without changing it', () => {
  const saved =
    '<h2>Contract</h2><p>Between <span data-field="client.name"></span> and <strong>us</strong>.</p>' +
    '<p data-clause="1">Services</p><p data-clause="2">These:</p><div data-field="services.table"></div>' +
    '<ul><li><p>One</p></li></ul><hr><p><u>Two</u> and <em>three</em><br>four</p>';

  expect(write(saved).getHTML()).toBe(saved);
});

test('Enter goes from the heading of a clause to its items, and leaves them after an empty one', () => {
  const editor = write('<p data-clause="1">Services</p>');
  const enter = () =>
    editor.view.someProp('handleKeyDown', (press) =>
      press(editor.view, new KeyboardEvent('keydown', { key: 'Enter' })),
    );
  editor.commands.setTextSelection(editor.state.doc.content.size - 1);
  enter();
  editor.commands.insertContent('One');
  enter();
  expect(editor.getHTML()).toBe('<p data-clause="1">Services</p><p data-clause="2">One</p><p data-clause="2"></p>');
  enter();
  expect(editor.getHTML()).toBe('<p data-clause="1">Services</p><p data-clause="2">One</p><p></p>');
});

test('two blocks in a row stay in their order, with room to write after them', () => {
  const editor = write('<p>One</p>');
  editor.commands.setTextSelection(4);
  insertField(editor, 'services.table', true);
  insertField(editor, 'paper.signatures', true);
  editor.commands.insertContent('Two');
  expect(editor.getHTML()).toBe(
    '<p>One</p><div data-field="services.table"></div><div data-field="paper.signatures"></div><p>Two</p>',
  );
});

test('finds the fields of a text and the names that nobody changed', () => {
  const text =
    '<p><span data-field="client.name"></span> {client_name}, {<strong>cf_2</strong>}</p>' +
    '<div data-field="services.table"></div><p><span data-field="client.name"></span> {client_name} { }</p>';

  expect(paperFields(text)).toEqual(['client.name', 'services.table']);
  expect(leftBraces(text)).toEqual(['{client_name}', '{cf_2}']);
});

test('a table or a place to sign is a value too', () => {
  const field = { name: 'services.table', group: '' };
  expect(isEmptyField(undefined)).toBe(true);
  expect(isEmptyField(field)).toBe(true);
  expect(isEmptyField({ ...field, table: { head: [], rows: [] } })).toBe(false);
  expect(isEmptyField({ ...field, signs: [{ name: 'Ana', about: [] }] })).toBe(false);
});
