import './rich.css';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Node } from '@tiptap/core';
import { EditorContent, useEditor, useEditorState, type Editor } from '@tiptap/react';
import { Avatar } from './Avatar';
import { Button } from './Button';
import { formatNumber } from './format';
import { t, type MessageKey } from './i18n';
import {
  IconAt,
  IconBold,
  IconClearFormat,
  IconEyeOff,
  IconItalic,
  IconLink,
  IconList,
  IconListOrdered,
  IconQuote,
  IconStrike,
  IconUnderline,
  IconUsers,
} from './icons';
import { EVERYONE, calling, choicesFor, type Choice } from './mentions';
import { FONTS, SIZES, WEB, linkOf } from './rich';
import { EXTENSIONS, PRESETS, Tool, preset, type Look } from './RichEditor';
import { draftOf, keepDraft, type TalkFieldProps } from './TalkField';

/** A call to someone. The server writes the name of now, so what is here only shows until then. */
const Mention = Node.create({
  name: 'mention',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: false,
  addAttributes: () => ({
    who: {
      default: '',
      parseHTML: (element: HTMLElement) => element.dataset.mention,
      renderHTML: ({ who }: { who: string }) => ({ 'data-mention': who }),
    },
    name: {
      default: '',
      parseHTML: (element: HTMLElement) => (element.textContent ?? '').replace(/^@/, ''),
      renderHTML: () => ({}),
    },
  }),
  parseHTML: () => [{ tag: 'span[data-mention]', priority: 100 }],
  renderHTML: ({ node, HTMLAttributes }) => ['span', HTMLAttributes, `@${node.attrs.name}`],
  renderText: ({ node }) => `@${node.attrs.name}`,
});

const MUTED = 'text-[var(--text-secondary)]';
const FOCUS = 'focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]';
const PICK = `h-8 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-base)] px-1.5 text-[13px] ${FOCUS} max-md:h-10`;
// The list of people, in pixels.
const LIST = { width: 300, height: 300 };

interface Place {
  start: number;
  top?: number;
  bottom?: number;
}

/** The editor of comments, with Tiptap. TalkField loads it. */
export default function TalkEditor({
  id,
  label,
  hint,
  send,
  start = '',
  autoFocus = false,
  me,
  circle,
  crowd,
  thing,
  onStart,
  onSend,
  onCancel,
  onWriting,
  onClose,
}: TalkFieldProps & { onClose: () => void }) {
  const [more, setMore] = useState(false);
  const [call, setCall] = useState<{ from: number; typed: string } | null>(null);
  // The @ whose list the person closed.
  const [shut, setShut] = useState(-1);
  const [at, setAt] = useState(0);
  const [place, setPlace] = useState<Place>({ start: 0 });
  const [error, setError] = useState<string>();
  const [sending, setSending] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const list = useId();
  const keys = useRef<(event: KeyboardEvent) => boolean>(() => false);
  const writing = useRef(onWriting);
  writing.current = onWriting;

  const look = (one: Editor) => {
    const { empty, $from, from } = one.state.selection;
    const before = $from.parent.textBetween(
      Math.max(0, $from.parentOffset - 60),
      $from.parentOffset,
      undefined,
      '\ufffc',
    );
    const typed = empty && $from.parent.isTextblock ? calling(before) : null;
    if (typed === null || !box.current) {
      setCall(null);
      setShut(-1);

      return;
    }
    const first = from - typed.length - 1;
    setCall({ from: first, typed });
    setAt(0);
    const caret = one.view.coordsAtPos(first);
    const edge = box.current.getBoundingClientRect();
    const rtl = getComputedStyle(box.current).direction === 'rtl';
    const inside = Math.max(
      0,
      Math.min(rtl ? edge.right - caret.right : caret.left - edge.left, edge.width - LIST.width),
    );
    const above = caret.bottom + LIST.height > window.innerHeight && caret.top > LIST.height;
    setPlace(
      above
        ? { start: inside, bottom: edge.bottom - caret.top + 6 }
        : { start: inside, top: caret.bottom - edge.top + 6 },
    );
  };

  const editor = useEditor({
    extensions: [...EXTENSIONS, Mention],
    content: draftOf(id) ?? start,
    autofocus: autoFocus ? 'end' : false,
    injectCSS: false,
    editorProps: {
      attributes: {
        role: 'textbox',
        'aria-label': label,
        'aria-multiline': 'true',
        'aria-autocomplete': 'list',
        dir: 'auto',
        class: 'rich talk px-3 py-2.5',
      },
      handleKeyDown: (_, event) => keys.current(event),
    },
    onUpdate: ({ editor: one }) => {
      keepDraft(id, one.isEmpty ? '' : one.getHTML());
      setError(undefined);
      writing.current?.(!one.isEmpty);
      look(one);
    },
    onSelectionUpdate: ({ editor: one }) => look(one),
  });
  const empty = useEditorState({ editor, selector: ({ editor: one }) => one.isEmpty });
  useEffect(() => {
    onStart?.();
    writing.current?.(!editor.isEmpty);

    return () => writing.current?.(false);
  }, []);

  const choices = useMemo(
    () => (call && circle ? choicesFor(call.typed, circle, me, t('core.comments.everyone')) : []),
    [call, circle, me],
  );
  const open = choices.filter((one) => !one.hidden);
  // After a name that nobody has, what follows a space is only text.
  const showing = !!call && !!circle && shut !== call.from && (choices.length > 0 || !call.typed.includes(' '));

  const take = (one: Choice) => {
    if (one.hidden || !call) return;
    editor
      .chain()
      .focus()
      .deleteRange({ from: call.from, to: editor.state.selection.from })
      .insertContent([
        { type: 'mention', attrs: { who: one.id, name: one.name } },
        { type: 'text', text: ' ' },
      ])
      .run();
  };
  const leave = () => {
    keepDraft(id, '');
    writing.current?.(false);
    onCancel?.();
    onClose();
  };
  const submit = async () => {
    if (sending || !editor.getText().trim()) return;
    setSending(true);
    editor.setEditable(false, false);
    const wrong = await onSend(editor.getHTML().replace(/(<p><\/p>)+$/, ''));
    if (!wrong) keepDraft(id, '');
    if (editor.isDestroyed) return;
    editor.setEditable(true, false);
    setSending(false);
    setError(wrong);
    if (wrong) editor.commands.focus();
    else {
      writing.current?.(false);
      onClose();
    }
  };
  keys.current = (event) => {
    const sends = event.ctrlKey || event.metaKey;
    if (showing) {
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        if (open.length > 0) setAt((at + (event.key === 'ArrowDown' ? 1 : open.length - 1)) % open.length);

        return true;
      }
      if ((event.key === 'Enter' && !sends) || event.key === 'Tab') {
        if (open[at]) take(open[at]);

        return choices.length > 0;
      }
      if (event.key === 'Escape') {
        setShut(call.from);
        event.stopPropagation();

        return true;
      }
    }
    if (event.key === 'Enter' && sends) {
      void submit();

      return true;
    }
    if (event.key === 'Escape' && onCancel && editor.isEmpty) {
      leave();

      return true;
    }

    return false;
  };

  return (
    <div className="space-y-1.5 text-start">
      <div
        ref={box}
        className="relative rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] focus-within:outline-2 focus-within:outline-offset-1 focus-within:outline-[var(--accent-solid)]"
      >
        <div className="relative">
          {empty && (
            <p
              aria-hidden="true"
              className={`pointer-events-none absolute start-3 end-3 top-2.5 truncate text-sm leading-[1.6] ${MUTED}`}
            >
              {hint}
            </p>
          )}
          <EditorContent
            editor={editor}
            className="max-h-[50vh] overflow-y-auto"
            onBlur={(event) => {
              if (!box.current?.contains(event.relatedTarget)) setCall(null);
            }}
          />
        </div>
        <div className="flex flex-wrap items-end gap-2 border-t border-[var(--border-subtle)] p-1.5">
          <Tools editor={editor} more={more} onMore={setMore} />
          <span className="ms-auto flex gap-1.5">
            {(onCancel || !empty) && (
              <Button variant="ghost" disabled={sending} onClick={leave}>
                {t(onCancel ? 'core.comments.cancel' : 'core.comments.discard')}
              </Button>
            )}
            <Button disabled={empty || sending} title={t('core.comments.keys')} onClick={() => void submit()}>
              {send}
            </Button>
          </span>
        </div>
        {showing && (
          <div
            id={list}
            role="listbox"
            aria-label={t('core.comments.mention_list')}
            style={{ insetInlineStart: place.start, top: place.top, bottom: place.bottom, width: LIST.width }}
            className="absolute z-40 max-h-72 max-w-full overflow-y-auto rounded-md border border-[var(--border-subtle)] bg-[var(--surface-elevated)] p-1 shadow-[var(--shadow-lg)]"
          >
            {choices.map((one) => (
              <Person
                key={one.id}
                one={one}
                on={open[at] === one}
                hint={
                  one.hidden
                    ? t('core.comments.hidden_from', { this: thing })
                    : one.id === EVERYONE
                      ? t('core.comments.everyone_hint', { crowd, count: circle.all.length })
                      : one.role
                }
                onTake={() => take(one)}
                onPoint={() => !one.hidden && setAt(open.indexOf(one))}
              />
            ))}
            {choices.length === 0 && (
              <p className={`px-2 py-2 text-sm ${MUTED}`}>{t('core.comments.nobody', { this: thing })}</p>
            )}
          </div>
        )}
        {/* The text keeps the focus, so the list has to speak for itself. */}
        <span aria-live="polite" className="sr-only">
          {showing && (open[at]?.name ?? choices[0]?.name)}
        </span>
      </div>
      {error && (
        <p role="alert" className="text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
    </div>
  );
}

interface PersonProps {
  one: Choice;
  on: boolean;
  hint?: string;
  onTake: () => void;
  onPoint: () => void;
}

function Person({ one, on, hint, onTake, onPoint }: PersonProps) {
  const row = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (on) row.current?.scrollIntoView({ block: 'nearest' });
  }, [on]);

  return (
    <div
      ref={row}
      role="option"
      aria-selected={on}
      aria-disabled={one.hidden}
      onMouseDown={(event) => {
        event.preventDefault(); // The text keeps its caret.
        onTake();
      }}
      onMouseMove={onPoint}
      className={`flex min-h-11 items-center gap-2.5 rounded px-2 py-1 text-sm ${one.hidden ? `cursor-not-allowed ${MUTED}` : 'cursor-pointer'} ${on ? 'bg-[var(--accent-soft)]' : ''}`}
    >
      {one.id === EVERYONE ? (
        <span
          className={`inline-flex size-7 shrink-0 items-center justify-center rounded-full border border-[var(--border-subtle)] ${MUTED}`}
        >
          <IconUsers className="size-3.5" />
        </span>
      ) : (
        <Avatar name={one.name} team />
      )}
      <span className="min-w-0 flex-1">
        <bdi className={`block truncate ${one.hidden ? '' : 'font-medium'}`}>{one.name}</bdi>
        {hint && <span className={`block truncate text-xs ${MUTED}`}>{hint}</span>}
      </span>
      {one.hidden && <IconEyeOff />}
    </div>
  );
}

interface ToolsProps {
  editor: Editor;
  more: boolean;
  onMore: (more: boolean) => void;
}

/** What most comments need, and the rest behind one button. */
function Tools({ editor, more, onMore }: ToolsProps) {
  const [link, setLink] = useState<string | null>(null);
  const [wrong, setWrong] = useState(false);
  const now = useEditorState({
    editor,
    selector: ({ editor: one }) => ({
      look: one.getAttributes('textStyle') as Look,
      bold: one.isActive('bold'),
      italic: one.isActive('italic'),
      underline: one.isActive('underline'),
      strike: one.isActive('strike'),
      bullets: one.isActive('bulletList'),
      numbers: one.isActive('orderedList'),
      quote: one.isActive('blockquote'),
      link: one.isActive('link'),
    }),
  });
  const run = () => editor.chain().focus();
  const dress = (look: Look) =>
    run()
      .setMark('textStyle', { ...look })
      .removeEmptyTextStyle()
      .run();
  const applyLink = () => {
    const typed = (link ?? '').trim();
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
    setLink(null);
  };
  const callSomeone = () => {
    const { $from } = editor.state.selection;
    const before = $from.parent.textBetween(0, $from.parentOffset, undefined, '\ufffc');
    run()
      .insertContent(before && !/\s$/.test(before) ? ' @' : '@')
      .run();
  };

  return (
    <div role="toolbar" aria-label={t('core.editor.toolbar')} className="min-w-0 flex-1 space-y-1 max-md:basis-full">
      <div className="flex flex-wrap items-center gap-0.5">
        <Tool label={t('core.comments.mention')} onClick={callSomeone}>
          <IconAt />
        </Tool>
        <Tool label={t('core.editor.bold')} active={now.bold} onClick={() => run().toggleBold().run()}>
          <IconBold />
        </Tool>
        <Tool label={t('core.editor.italic')} active={now.italic} onClick={() => run().toggleItalic().run()}>
          <IconItalic />
        </Tool>
        <Tool label={t('core.editor.bullets')} active={now.bullets} onClick={() => run().toggleBulletList().run()}>
          <IconList />
        </Tool>
        <Tool
          label={t('core.editor.link')}
          active={now.link}
          expanded={link !== null}
          onClick={() => {
            setWrong(false);
            setLink(link === null ? String(editor.getAttributes('link').href ?? '') : null);
          }}
        >
          <IconLink />
        </Tool>
        <Tool label={t('core.comments.more')} expanded={more} onClick={() => onMore(!more)}>
          <span aria-hidden="true" className={`text-[13px] ${more ? 'font-semibold' : ''}`}>
            {t('core.comments.letters')}
          </span>
        </Tool>
      </div>
      {link !== null && (
        <div className="flex flex-wrap items-center gap-1.5">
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
              if (event.key === 'Enter') {
                event.preventDefault();
                applyLink();
              }
              if (event.key === 'Escape') {
                event.stopPropagation();
                setLink(null);
              }
            }}
            className={`min-h-9 min-w-0 flex-1 rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-2 text-sm ${FOCUS}`}
          />
          <Button onClick={applyLink}>{t('core.editor.link_apply')}</Button>
          {wrong && (
            <p role="alert" className="w-full text-xs text-[var(--status-danger)]">
              {t('core.editor.link_wrong')}
            </p>
          )}
        </div>
      )}
      {more && (
        <div className="flex flex-wrap items-center gap-1">
          <select
            aria-label={t('core.editor.font')}
            className={`${PICK} w-28`}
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
            className={`${PICK} tabular-nums`}
            value={now.look.size ?? '14'}
            onChange={({ target }) => dress({ size: target.value === '14' ? null : target.value })}
          >
            {SIZES.map((size) => (
              <option key={size} value={size}>
                {formatNumber(Number(size))}
              </option>
            ))}
          </select>
          <Tool label={t('core.editor.underline')} active={now.underline} onClick={() => run().toggleUnderline().run()}>
            <IconUnderline />
          </Tool>
          <Tool label={t('core.editor.strike')} active={now.strike} onClick={() => run().toggleStrike().run()}>
            <IconStrike />
          </Tool>
          <Tool label={t('core.editor.numbers')} active={now.numbers} onClick={() => run().toggleOrderedList().run()}>
            <IconListOrdered />
          </Tool>
          <Tool label={t('core.editor.quote')} active={now.quote} onClick={() => run().toggleBlockquote().run()}>
            <IconQuote />
          </Tool>
          <Tool label={t('core.editor.clear')} onClick={() => run().unsetAllMarks().clearNodes().run()}>
            <IconClearFormat />
          </Tool>
          <span role="group" aria-label={t('core.editor.color')} className="flex flex-wrap items-center gap-1 ps-1">
            {PRESETS.map((name, index) => {
              const label = t(`core.editor.ink_${index + 1}` as MessageKey);

              return (
                <button
                  key={name}
                  type="button"
                  title={label}
                  aria-label={label}
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => dress({ ink: preset(name) })}
                  className={`size-6 rounded-full border border-[var(--border-subtle)] max-md:size-8 ${FOCUS}`}
                  style={{ background: `var(${name})` }}
                />
              );
            })}
            <button
              type="button"
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => dress({ ink: null })}
              className={`min-h-8 rounded-md px-2 text-xs underline underline-offset-4 ${MUTED} ${FOCUS}`}
            >
              {t('core.editor.color_default')}
            </button>
          </span>
        </div>
      )}
    </div>
  );
}
