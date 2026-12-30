import './paper.css';
import { useImperativeHandle, useMemo, useRef } from 'react';
import { Extension, Node, type Command } from '@tiptap/core';
import { Plugin } from '@tiptap/pm/state';
import { Decoration, DecorationSet } from '@tiptap/pm/view';
import { EditorContent, useEditor, useEditorState, type Editor } from '@tiptap/react';
import StarterKit from '@tiptap/starter-kit';
import { t } from './i18n';
import { IconBold, IconItalic, IconList, IconPageBreak, IconRedo, IconUnderline, IconUndo } from './icons';
import { numberBlocks, paperFieldName } from './paper';
import type { PaperWriterProps } from './PaperWriter';
import { Tool } from './RichEditor';

/** What the editor asks while it draws. It changes without another editor. */
export interface PaperSetting extends Pick<PaperWriterProps, 'numbers' | 'clause'> {
  nameOf: (field: string) => string;
}

/** Changes what the paragraph of the cursor is, also right after another one starts. */
const turnInto =
  (clause: string | null): Command =>
  ({ tr }) => {
    const { $from } = tr.selection;
    if ($from.parent.type.name === 'paragraph') tr.setNodeMarkup($from.before(), undefined, { clause });

    return true;
  };

/** The heading of a clause ("1") and an item of it ("2"), which are paragraphs. */
const Clause = Extension.create({
  name: 'clause',
  priority: 200, // Before the Enter of the editor.
  addGlobalAttributes: () => [
    {
      types: ['paragraph'],
      attributes: {
        clause: {
          default: null,
          parseHTML: (element: HTMLElement) =>
            ['1', '2'].includes(element.dataset.clause ?? '') ? element.dataset.clause : null,
          renderHTML: ({ clause }: { clause?: string | null }) => (clause ? { 'data-clause': clause } : {}),
        },
      },
    },
  ],
  addKeyboardShortcuts() {
    return {
      Enter: ({ editor }) => {
        const { $from, empty } = editor.state.selection;
        const { clause } = $from.parent.attrs as { clause?: string };
        if (!empty || !clause || $from.parent.type.name !== 'paragraph') return false;
        // An item without a text ends the clause, as in a list.
        if ($from.parent.content.size === 0) return editor.commands.command(turnInto(null));
        if (clause !== '1' || $from.parentOffset !== $from.parent.content.size) return false;

        return editor.chain().splitBlock().command(turnInto('2')).run();
      },
      Backspace: ({ editor }) => {
        const { $from, empty } = editor.state.selection;
        if (!empty || $from.parentOffset > 0 || !$from.parent.attrs.clause) return false;

        return editor.commands.command(turnInto(null));
      },
    };
  },
});

const fieldNode = (setting: { current: PaperSetting }, inline: boolean) =>
  Node.create({
    name: inline ? 'field' : 'fieldBlock',
    group: inline ? 'inline' : 'block',
    inline,
    atom: true,
    addAttributes: () => ({
      name: {
        default: '',
        parseHTML: (element: HTMLElement) => element.dataset.field,
        renderHTML: ({ name }: { name: string }) => ({ 'data-field': name }),
      },
    }),
    parseHTML: () => [{ tag: `${inline ? 'span' : 'div'}[data-field]`, priority: 100 }],
    renderHTML: ({ HTMLAttributes }) => [inline ? 'span' : 'div', HTMLAttributes],
    renderText: ({ node }) => setting.current.nameOf(String(node.attrs.name)),
    addNodeView() {
      return ({ node }) => {
        const dom = document.createElement(inline ? 'span' : 'div');
        dom.dataset.field = String(node.attrs.name);
        dom.append(
          Object.assign(document.createElement('span'), {
            className: 'paper-chip',
            textContent: setting.current.nameOf(String(node.attrs.name)),
          }),
        );

        return { dom };
      };
    },
  });

/** Shows the numbers of the clauses, which are never in the text, and names the breaks of page. */
const Numbers = (setting: { current: PaperSetting }) =>
  Extension.create({
    name: 'numbers',
    addProseMirrorPlugins: () => [
      new Plugin({
        props: {
          decorations: ({ doc }) => {
            const clauses: string[] = [];
            doc.forEach((node) => clauses.push(String(node.attrs.clause ?? '')));
            const starts = numberBlocks(clauses, setting.current.numbers, setting.current.clause);
            const marks: Decoration[] = [];
            doc.forEach((node, at, index) => {
              const attributes =
                node.type.name === 'horizontalRule'
                  ? { 'data-label': t('core.paper.page_break') }
                  : starts[index] && { 'data-number': starts[index] };
              if (attributes) marks.push(Decoration.node(at, at + node.nodeSize, attributes));
            });

            return DecorationSet.create(doc, marks);
          },
        },
      }),
    ],
  });

export const paperExtensions = (setting: { current: PaperSetting }) => [
  StarterKit.configure({
    heading: { levels: [2] },
    code: false,
    codeBlock: false,
    strike: false,
    blockquote: false,
    link: false,
  }),
  Clause,
  fieldNode(setting, true),
  fieldNode(setting, false),
  Numbers(setting),
];

/** Puts a field at the cursor. One that stands alone goes after the block of the cursor, and leaves the cursor after it. */
export function insertField(editor: Editor, name: string, block = false) {
  if (!block) return editor.chain().focus().insertContent({ type: 'field', attrs: { name } }).run();
  const { doc, selection } = editor.state;
  const { $to } = selection;
  const inside = $to.depth > 0;
  const empty = inside && $to.depth === 1 && $to.parent.content.size === 0;
  const from = empty ? $to.before(1) : inside ? $to.after(1) : selection.to;
  const to = empty ? $to.after(1) : from;
  const next = doc.resolve(to).nodeAfter;

  return editor
    .chain()
    .focus()
    .insertContentAt({ from, to }, [
      { type: 'fieldBlock', attrs: { name } },
      ...(next?.isTextblock ? [] : [{ type: 'paragraph' }]),
    ])
    .setTextSelection(from + 2)
    .run();
}

const htmlOf = (editor: Editor) => (editor.isEmpty ? '' : editor.getHTML());

const KINDS = { text: null, title: null, clause: '1', item: '2' };
type Kind = keyof typeof KINDS;

/** The editor of the text of a document, with Tiptap. PaperWriter loads it. */
export default function PaperEditor({
  label,
  value,
  fields,
  numbers,
  clause,
  extra,
  handle,
  onStart,
  onChange,
}: PaperWriterProps) {
  const setting = useRef<PaperSetting>({ numbers, clause, nameOf: String });
  setting.current = {
    numbers,
    clause,
    nameOf: (name) => {
      const field = fields.find((one) => one.name === name);

      return field ? paperFieldName(field) : t('core.paper.field_gone');
    },
  };
  const extensions = useMemo(() => paperExtensions(setting), []);
  const changed = useRef(onChange);
  changed.current = onChange;
  const editor = useEditor({
    extensions,
    content: value,
    injectCSS: false, // paper.css has what it needs, and the Content Security Policy refuses the rest.
    editorProps: {
      attributes: {
        role: 'textbox',
        'aria-label': label,
        'aria-multiline': 'true',
        dir: 'auto',
        class: 'paper-text paper-writing',
      },
      // A text from elsewhere has titles of many sizes.
      transformPastedHTML: (html) =>
        html
          .replace(/<(\/?)h1\b/gi, '<$1h2')
          .replace(/<h[3-6]\b/gi, '<p')
          .replace(/<\/h[3-6]>/gi, '</p>'),
    },
    onCreate: ({ editor: now }) => {
      onStart(htmlOf(now));
    },
    onUpdate: ({ editor: now }) => {
      changed.current(htmlOf(now));
    },
  });
  useImperativeHandle(handle, () => ({
    insert: ({ name, block }) => insertField(editor, name, block),
  }));

  return (
    <div className="rounded-lg border border-[var(--border-strong)] bg-[var(--surface-base)] focus-within:outline-2 focus-within:outline-offset-1 focus-within:outline-[var(--accent-solid)]">
      <Toolbar editor={editor} extra={extra} />
      <EditorContent editor={editor} />
    </div>
  );
}

function Toolbar({ editor, extra }: { editor: Editor } & Pick<PaperWriterProps, 'extra'>) {
  const now = useEditorState({
    editor,
    selector: ({ editor: one }) => ({
      kind: (one.isActive('heading')
        ? 'title'
        : one.isActive('paragraph', { clause: '1' })
          ? 'clause'
          : one.isActive('paragraph', { clause: '2' })
            ? 'item'
            : 'text') as Kind,
      bold: one.isActive('bold'),
      italic: one.isActive('italic'),
      underline: one.isActive('underline'),
      bullets: one.isActive('bulletList'),
      canUndo: one.can().undo(),
      canRedo: one.can().redo(),
    }),
  });
  const run = () => editor.chain().focus();

  return (
    <div
      role="toolbar"
      aria-label={t('core.editor.toolbar')}
      className="sticky top-13 z-10 flex flex-wrap items-center gap-x-0.5 gap-y-1 rounded-t-lg border-b border-[var(--border-subtle)] bg-[var(--surface-base)] p-1.5"
    >
      <select
        aria-label={t('core.editor.block')}
        value={now.kind}
        onChange={({ target }) => {
          const kind = target.value as Kind;
          if (kind === 'title') run().clearNodes().setHeading({ level: 2 }).run();
          else run().clearNodes().setNode('paragraph', { clause: KINDS[kind] }).run();
        }}
        className="me-1 h-9 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-base)] px-2 text-[13px] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:h-11"
      >
        <option value="text">{t('core.editor.text')}</option>
        <option value="title">{t('core.editor.title')}</option>
        <option value="clause">{t('core.paper.kind_clause')}</option>
        <option value="item">{t('core.paper.kind_item')}</option>
      </select>
      <Tool label={t('core.editor.bold')} active={now.bold} onClick={() => run().toggleBold().run()}>
        <IconBold />
      </Tool>
      <Tool label={t('core.editor.italic')} active={now.italic} onClick={() => run().toggleItalic().run()}>
        <IconItalic />
      </Tool>
      <Tool label={t('core.editor.underline')} active={now.underline} onClick={() => run().toggleUnderline().run()}>
        <IconUnderline />
      </Tool>
      <Tool
        label={t('core.editor.bullets')}
        active={now.bullets}
        onClick={() => run().updateAttributes('paragraph', { clause: null }).toggleBulletList().run()}
      >
        <IconList />
      </Tool>
      <Tool label={t('core.paper.new_page')} onClick={() => run().setHorizontalRule().run()}>
        <IconPageBreak />
      </Tool>
      <Tool label={t('core.editor.undo')} disabled={!now.canUndo} onClick={() => run().undo().run()}>
        <IconUndo />
      </Tool>
      <Tool label={t('core.editor.redo')} disabled={!now.canRedo} onClick={() => run().redo().run()}>
        <IconRedo />
      </Tool>
      {extra && <span className="ms-auto">{extra}</span>}
    </div>
  );
}
