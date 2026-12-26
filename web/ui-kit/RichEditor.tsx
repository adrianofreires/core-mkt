import './rich.css';
import { useRef, useState, type ReactNode } from 'react';
import { Extension } from '@tiptap/core';
import { TextStyle } from '@tiptap/extension-text-style';
import { EditorContent, useEditor, useEditorState, type Editor } from '@tiptap/react';
import StarterKit from '@tiptap/starter-kit';
import { Button } from './Button';
import { t, type MessageKey } from './i18n';
import {
  IconBold,
  IconClearFormat,
  IconItalic,
  IconLetter,
  IconLink,
  IconList,
  IconListOrdered,
  IconQuote,
  IconRedo,
  IconStrike,
  IconUnderline,
  IconUndo,
} from './icons';
import { FONTS, SIZES, WEB, fontOf, inkOf, linkOf, sizeOf } from './rich';
import type { RichFieldProps } from './RichField';
import { useDismiss } from './useDismiss';

export interface Look {
  font?: string | null;
  size?: string | null;
  ink?: string | null;
}

/** The font, the size, and the color, as sdk.Rich keeps them. It also reads those of a text from elsewhere. */
const Looks = Extension.create({
  name: 'looks',
  addGlobalAttributes() {
    const attribute = (name: keyof Look, read: (style: CSSStyleDeclaration) => string | null) => ({
      default: null,
      parseHTML: (element: HTMLElement) => element.dataset[name] ?? read(element.style),
      renderHTML: (look: Look) => {
        const value = look[name];
        if (!value) return {};

        return { [`data-${name}`]: value, ...(name === 'ink' ? { style: `--ink: ${value}` } : {}) };
      },
    });

    return [
      {
        types: ['textStyle'],
        attributes: {
          font: attribute('font', (style) => fontOf(style.fontFamily)),
          size: attribute('size', (style) => sizeOf(style.fontSize)),
          ink: attribute('ink', (style) => inkOf(style.color)),
        },
      },
    ];
  },
});

// Tiptap's own reads only a span with a style, and sdk.Rich keeps the looks in data attributes.
const Style = TextStyle.extend({
  parseHTML: () => [
    { tag: 'span[style], span[data-font], span[data-size], span[data-ink]', consuming: false, getAttrs: () => ({}) },
  ],
});

export const EXTENSIONS = [
  StarterKit.configure({
    heading: { levels: [2, 3] },
    code: false,
    codeBlock: false,
    horizontalRule: false,
    link: { openOnClick: false, protocols: ['mailto'] },
  }),
  Style,
  Looks,
];
export const PRESETS = [1, 2, 3, 4, 5, 6, 7, 8, 9].map((number) => `--ink-${number}`);
const MUTED = 'text-[var(--text-secondary)]';
const FOCUS = 'focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]';
const SELECT = `h-9 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-base)] px-2 text-[13px] ${FOCUS} max-md:h-11`;

/** The editor of rich texts, with Tiptap. RichField loads it only when someone is going to write. */
export default function RichEditor({
  label,
  value,
  autoFocus = false,
  onChange,
}: Omit<RichFieldProps, 'error' | 'labelHidden'>) {
  const changed = useRef(onChange);
  changed.current = onChange;
  const editor = useEditor({
    extensions: EXTENSIONS,
    content: value,
    autofocus: autoFocus ? 'end' : false,
    injectCSS: false, // rich.css has what it needs, and the Content Security Policy refuses the rest.
    editorProps: {
      attributes: { role: 'textbox', 'aria-label': label, 'aria-multiline': 'true', dir: 'auto', class: 'rich p-3' },
    },
    onUpdate: ({ editor: now }) => changed.current(now.isEmpty ? '' : now.getHTML()),
  });

  return (
    <div className="rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] focus-within:outline-2 focus-within:outline-offset-1 focus-within:outline-[var(--accent-solid)]">
      <Toolbar editor={editor} />
      <EditorContent editor={editor} className="max-h-[60vh] overflow-y-auto" />
    </div>
  );
}

function Toolbar({ editor }: { editor: Editor }) {
  const [panel, setPanel] = useState<'' | 'ink' | 'link'>('');
  const [link, setLink] = useState('');
  const [wrong, setWrong] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useDismiss(box, panel !== '', () => setPanel(''));

  const now = useEditorState({
    editor,
    selector: ({ editor: one }) => ({
      look: one.getAttributes('textStyle') as Look,
      block: one.isActive('heading', { level: 2 }) ? 'h2' : one.isActive('heading', { level: 3 }) ? 'h3' : 'p',
      bold: one.isActive('bold'),
      italic: one.isActive('italic'),
      underline: one.isActive('underline'),
      strike: one.isActive('strike'),
      bullets: one.isActive('bulletList'),
      numbers: one.isActive('orderedList'),
      quote: one.isActive('blockquote'),
      link: one.isActive('link'),
      canUndo: one.can().undo(),
      canRedo: one.can().redo(),
    }),
  });

  const run = () => editor.chain().focus();
  const dress = (look: Look, chain = run()) =>
    chain
      .setMark('textStyle', { ...look })
      .removeEmptyTextStyle()
      .run();
  const usual = { h2: '18', h3: '15', p: '14' }[now.block] ?? '14';
  const size = now.look.size ?? usual;

  const applyLink = () => {
    const typed = link.trim();
    const address = linkOf(typed);
    if (typed && !address) return setWrong(true);
    if (!address) run().extendMarkRange('link').unsetLink().run();
    else if (editor.state.selection.empty && !now.link)
      run()
        .insertContent([
          { type: 'text', text: typed, marks: [{ type: 'link', attrs: { href: address } }] },
          { type: 'text', text: ' ' },
        ])
        .run();
    else run().extendMarkRange('link').setLink({ href: address }).run();
    setPanel('');
  };

  return (
    <div
      ref={box}
      role="toolbar"
      aria-label={t('core.editor.toolbar')}
      // A drawer around the editor would close with the same key.
      onKeyDown={(event) => {
        if (event.key !== 'Escape' || !panel) return;
        event.preventDefault();
        event.stopPropagation();
        setPanel('');
      }}
      className="border-b border-[var(--border-subtle)] p-1.5"
    >
      <div className="flex flex-wrap items-center gap-x-0.5 gap-y-1">
        <select
          aria-label={t('core.editor.block')}
          className={SELECT}
          value={now.block}
          onChange={({ target }) =>
            target.value === 'p'
              ? run().setParagraph().run()
              : run()
                  .setHeading({ level: target.value === 'h2' ? 2 : 3 })
                  .run()
          }
        >
          <option value="p">{t('core.editor.text')}</option>
          <option value="h2">{t('core.editor.title')}</option>
          <option value="h3">{t('core.editor.subtitle')}</option>
        </select>
        <select
          aria-label={t('core.editor.font')}
          className={`${SELECT} ms-1 w-32`}
          value={now.look.font ?? ''}
          onChange={({ target }) => dress({ font: target.value || null })}
        >
          <option value="">{t('core.editor.font_default')}</option>
          {FONTS.map((font) => (
            <option key={font} value={font}>
              {t(`core.editor.font_${font}` as MessageKey)}
            </option>
          ))}
        </select>
        <select
          aria-label={t('core.editor.size')}
          className={`${SELECT} ms-1 tabular-nums`}
          value={size}
          onChange={({ target }) => dress({ size: target.value === usual ? null : target.value })}
        >
          {[...new Set([...SIZES, size])]
            .sort((a, b) => Number(a) - Number(b))
            .map((one) => (
              <option key={one}>{one}</option>
            ))}
        </select>
        <Tool
          label={t('core.editor.color')}
          expanded={panel === 'ink'}
          onClick={() => setPanel(panel === 'ink' ? '' : 'ink')}
        >
          <span className="flex flex-col items-center">
            <IconLetter />
            <span className="h-[3px] w-4 rounded-full" style={{ background: now.look.ink ?? 'var(--text-primary)' }} />
          </span>
        </Tool>
        <Tool label={t('core.editor.bold')} active={now.bold} onClick={() => run().toggleBold().run()}>
          <IconBold />
        </Tool>
        <Tool label={t('core.editor.italic')} active={now.italic} onClick={() => run().toggleItalic().run()}>
          <IconItalic />
        </Tool>
        <Tool label={t('core.editor.underline')} active={now.underline} onClick={() => run().toggleUnderline().run()}>
          <IconUnderline />
        </Tool>
        <Tool label={t('core.editor.strike')} active={now.strike} onClick={() => run().toggleStrike().run()}>
          <IconStrike />
        </Tool>
        <Tool label={t('core.editor.bullets')} active={now.bullets} onClick={() => run().toggleBulletList().run()}>
          <IconList />
        </Tool>
        <Tool label={t('core.editor.numbers')} active={now.numbers} onClick={() => run().toggleOrderedList().run()}>
          <IconListOrdered />
        </Tool>
        <Tool label={t('core.editor.quote')} active={now.quote} onClick={() => run().toggleBlockquote().run()}>
          <IconQuote />
        </Tool>
        <Tool
          label={t('core.editor.link')}
          active={now.link}
          expanded={panel === 'link'}
          onClick={() => {
            setLink(String(editor.getAttributes('link').href ?? ''));
            setWrong(false);
            setPanel(panel === 'link' ? '' : 'link');
          }}
        >
          <IconLink />
        </Tool>
        <Tool label={t('core.editor.clear')} onClick={() => run().unsetAllMarks().clearNodes().run()}>
          <IconClearFormat />
        </Tool>
        <Tool label={t('core.editor.undo')} disabled={!now.canUndo} onClick={() => run().undo().run()}>
          <IconUndo />
        </Tool>
        <Tool label={t('core.editor.redo')} disabled={!now.canRedo} onClick={() => run().redo().run()}>
          <IconRedo />
        </Tool>
      </div>
      {panel === 'ink' && (
        <Panel label={t('core.editor.color')}>
          {PRESETS.map((name, index) => (
            <button
              key={name}
              type="button"
              aria-label={t(`core.editor.ink_${index + 1}` as MessageKey)}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => {
                dress({ ink: preset(name) });
                setPanel('');
              }}
              className={`size-8 rounded-md border border-[var(--border-subtle)] max-md:size-10 ${FOCUS}`}
              style={{ background: `var(${name})` }}
            />
          ))}
          <label className="flex min-h-9 items-center gap-2 text-[13px]">
            {t('core.editor.color_other')}
            <input
              type="color"
              value={now.look.ink ?? preset(PRESETS[5])}
              // The field has to keep the focus while someone moves inside it.
              onChange={(event) => dress({ ink: event.target.value }, editor.chain())}
              className="h-8 w-10 cursor-pointer rounded border border-[var(--border-strong)] bg-transparent p-0.5"
            />
          </label>
          <Button
            variant="ghost"
            onClick={() => {
              dress({ ink: null });
              setPanel('');
            }}
          >
            {t('core.editor.color_default')}
          </Button>
        </Panel>
      )}
      {panel === 'link' && (
        <Panel label={t('core.editor.link')}>
          <input
            autoFocus
            aria-label={t('core.editor.link_address')}
            aria-invalid={wrong}
            placeholder={WEB}
            value={link}
            onChange={(event) => {
              setLink(event.target.value);
              setWrong(false);
            }}
            onKeyDown={(event) => {
              if (event.key !== 'Enter') return;
              event.preventDefault();
              applyLink();
            }}
            className={`min-w-0 flex-1 basis-48 rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 py-1.5 text-sm ${FOCUS}`}
          />
          <Button onClick={applyLink}>{t('core.editor.link_apply')}</Button>
          {now.link && (
            <Button
              variant="ghost"
              onClick={() => {
                run().extendMarkRange('link').unsetLink().run();
                setPanel('');
              }}
            >
              {t('core.editor.link_remove')}
            </Button>
          )}
          {wrong && (
            <p role="alert" className="w-full text-xs text-[var(--status-danger)]">
              {t('core.editor.link_wrong')}
            </p>
          )}
        </Panel>
      )}
    </div>
  );
}

export const preset = (name: string) =>
  getComputedStyle(document.documentElement).getPropertyValue(name).trim().toLowerCase();

interface ToolProps {
  label: string;
  active?: boolean;
  expanded?: boolean;
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
}

export function Tool({ label, active, expanded, disabled, onClick, children }: ToolProps) {
  return (
    <button
      type="button"
      title={label}
      aria-label={label}
      aria-pressed={active}
      aria-expanded={expanded}
      disabled={disabled}
      // The text keeps its selection.
      onMouseDown={(event) => event.preventDefault()}
      onClick={onClick}
      className={`inline-flex size-8 items-center justify-center rounded-md hover:bg-[var(--surface-subtle)] disabled:opacity-35 max-md:size-11 ${FOCUS} ${
        active ? 'bg-[var(--surface-subtle)] text-[var(--text-primary)]' : MUTED
      }`}
    >
      {children}
    </button>
  );
}

function Panel({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div
      role="group"
      aria-label={label}
      className="mt-1.5 flex flex-wrap items-center gap-1.5 border-t border-[var(--border-subtle)] px-1 pt-2 pb-1"
    >
      {children}
    </div>
  );
}
