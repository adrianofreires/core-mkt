import { useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react';
import {
  Button,
  IconButton,
  IconChevronDown,
  IconChevronUp,
  IconGrip,
  IconMore,
  IconPencil,
  IconText,
  IconTrash,
  Menu,
  ProgressBar,
  TextField,
  t,
} from '../../../web/ui-kit';
import { linesOf, newId, type Change, type Checklist, type Item } from './checklists';
import { CARD, H2, INPUT, MUTED } from './look';

const MAX_ITEMS = 200;
const MAX_TEXT = 200;
const MAX_ABOUT = 2000;
const MAX_NAME = 80;
const QUIET =
  'min-h-8 rounded underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]';

interface ChecklistsProps {
  lists: Checklist[];
  error?: string;
  canEdit: boolean;
  /** Off while the record does not exist yet: there is nothing done. */
  canCheck?: boolean;
  onChange: (change: Change) => void;
}

/** The checklists of a record. */
export function Checklists({ lists, error, canEdit, canCheck = canEdit, onChange }: ChecklistsProps) {
  const [naming, setNaming] = useState<string>();
  const [undo, setUndo] = useState<{ text: string; change: Change }>();
  const run = (change: Change, back?: { text: string; change: Change }) => {
    setUndo(back);
    onChange(change);
  };
  const create = () => {
    run({ op: 'list_add', list: newId(), name: naming?.trim() || t('core.checklist.title') });
    setNaming(undefined);
  };

  return (
    <div className="space-y-4">
      {lists.length === 0 && naming === undefined && (
        <section className={`${CARD} space-y-3 p-5`}>
          <h2 className={H2}>{t('core.checklist.title')}</h2>
          <p className={`text-sm ${MUTED}`}>{canEdit ? t('core.checklist.help') : t('core.checklist.empty')}</p>
          {canEdit && <Button onClick={() => setNaming('')}>{t('core.checklist.create')}</Button>}
        </section>
      )}
      {lists.map((list, at) => (
        <OneChecklist
          key={list.id}
          list={list}
          canEdit={canEdit}
          canCheck={canCheck}
          run={run}
          remove={() =>
            run(
              { op: 'list_remove', list: list.id },
              {
                text: t('core.checklist.removed', { name: list.name }),
                change: { op: 'list_restore', list: list.id, was: list, at },
              },
            )
          }
        />
      ))}
      {error && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {error}
        </p>
      )}
      <p role="status" className="empty:hidden">
        {undo && (
          <span className="flex flex-wrap items-center gap-3 text-sm">
            <span className={MUTED}>{undo.text}</span>
            <button type="button" className={`${QUIET} font-medium`} onClick={() => run(undo.change)}>
              {t('core.checklist.undo')}
            </button>
          </span>
        )}
      </p>
      {canEdit && naming !== undefined && (
        // Not a form: this may be inside one.
        <div className={`${CARD} flex flex-wrap items-end gap-2 p-5`}>
          <div className="min-w-0 flex-1 basis-56">
            <TextField
              label={t('core.checklist.name')}
              autoFocus
              autoComplete="off"
              maxLength={MAX_NAME}
              placeholder={t('core.checklist.title')}
              value={naming}
              onChange={(event) => setNaming(event.target.value)}
              onKeyDown={onEnter(create)}
            />
          </div>
          <Button onClick={create}>{t('core.checklist.create_action')}</Button>
          <Button variant="ghost" onClick={() => setNaming(undefined)}>
            {t('core.form.cancel')}
          </Button>
        </div>
      )}
      {canEdit && naming === undefined && lists.length > 0 && (
        <Button variant="ghost" onClick={() => setNaming('')}>
          {t('core.checklist.create_another')}
        </Button>
      )}
    </div>
  );
}

const onEnter = (run: () => void) => (event: KeyboardEvent) => {
  if (event.key !== 'Enter' || event.nativeEvent.isComposing) return;
  event.preventDefault();
  run();
};

interface OneChecklistProps {
  list: Checklist;
  canEdit: boolean;
  canCheck: boolean;
  run: (change: Change, undo?: { text: string; change: Change }) => void;
  remove: () => void;
}

function OneChecklist({ list, canEdit, canCheck, run, remove }: OneChecklistProps) {
  const [open, setOpen] = useState<string[]>([]);
  const [hidesDone, setHidesDone] = useState(false);
  const [editing, setEditing] = useState<{ id: string; what: 'text' | 'about' }>();
  const [renaming, setRenaming] = useState(false);
  const [text, setText] = useState('');
  const [tooLong, setTooLong] = useState(false);
  const [said, setSaid] = useState('');
  // While someone drags, the order is only here. The change leaves when they let go.
  const [dragged, setDragged] = useState<{ id: string; order: string[] }>();
  const rows = useRef<HTMLUListElement>(null);

  const saved = list.items ?? [];
  const items = dragged ? [...saved].sort((a, b) => dragged.order.indexOf(a.id) - dragged.order.indexOf(b.id)) : saved;
  const done = items.filter((item) => item.by).length;
  const described = items.filter((item) => item.about).map((item) => item.id);
  const allOpen = described.length > 0 && described.every((id) => open.includes(id));
  const visible = hidesDone ? items.filter((item) => !item.by) : items;

  const place = (order: string[], id: string, to: number) => {
    const rest = order.filter((one) => one !== id);

    return [...rest.slice(0, to), id, ...rest.slice(to)];
  };
  const move = (item: Item, order: string[]) => {
    const at = order.indexOf(item.id);
    if (saved[at]?.id === item.id) return;
    run({ op: 'item_move', item: item.id, before: order[at + 1] ?? '' });
    setSaid(t('core.checklist.moved', { text: item.text, position: at + 1, count: items.length }));
  };
  const step = (item: Item, by: number) => {
    const at = items.indexOf(item) + by;
    const order = items.map(({ id }) => id);
    if (at >= 0 && at < items.length) move(item, place(order, item.id, at));
  };

  // The row moves in the page while it is dragged, so the window follows the pointer, not the handle.
  const grab = (event: PointerEvent<HTMLElement>, item: Item) => {
    if (event.button) return;
    event.preventDefault();
    event.currentTarget.focus();
    let order = items.map(({ id }) => id);
    setDragged({ id: item.id, order });

    const follow = ({ clientY }: globalThis.PointerEvent) => {
      const boxes = [...(rows.current?.children ?? [])].map((row) => {
        const { top, height } = row.getBoundingClientRect();

        return { id: (row as HTMLElement).dataset.id!, middle: top + height / 2 };
      });
      const from = boxes.findIndex(({ id }) => id === item.id);
      const target =
        boxes.slice(0, from).find(({ middle }) => clientY < middle) ??
        boxes.slice(from + 1).findLast(({ middle }) => clientY > middle);
      if (!target) return;
      order = place(order, item.id, order.indexOf(target.id));
      setDragged({ id: item.id, order });
    };
    const drop = ({ type }: Event) => {
      window.removeEventListener('pointermove', follow);
      window.removeEventListener('pointerup', drop);
      window.removeEventListener('pointercancel', drop);
      if (type === 'pointerup') move(item, order);
      setDragged(undefined);
    };
    window.addEventListener('pointermove', follow);
    window.addEventListener('pointerup', drop);
    window.addEventListener('pointercancel', drop);
  };

  const add = (lines: string[]) => {
    const long = lines.some((line) => line.length > MAX_TEXT) || lines.length + items.length > MAX_ITEMS;
    setTooLong(long);
    if (long || lines.length === 0) return;
    run({ op: 'item_add', list: list.id, items: lines.map((line) => ({ id: newId(), text: line })) });
    setText('');
  };
  const edit = (item: Item, part: Partial<Item>) => {
    setEditing(undefined);
    const next = { text: item.text, about: item.about ?? '', ...part };
    if (!next.text || (next.text === item.text && next.about === (item.about ?? ''))) return;
    run({ op: 'item_edit', item: item.id, ...next });
  };
  const toggle = (id: string) => setOpen(open.includes(id) ? open.filter((one) => one !== id) : [...open, id]);

  return (
    <section aria-label={list.name} className={CARD}>
      <div className="space-y-3 p-5 pb-3">
        <div className="flex min-h-9 items-center gap-2">
          {renaming ? (
            <LineInput
              label={t('core.checklist.name')}
              value={list.name}
              max={MAX_NAME}
              className="flex-1 font-semibold"
              onDone={(name) => {
                setRenaming(false);
                if (name && name !== list.name) run({ op: 'list_rename', list: list.id, name });
              }}
            />
          ) : (
            <h2 className={`min-w-0 flex-1 break-words ${H2}`}>
              <bdi>{list.name}</bdi>
            </h2>
          )}
          {canCheck && (
            <span className={`text-xs tabular-nums ${MUTED}`}>
              {t('core.records.progress', { done, total: items.length })}
            </span>
          )}
          {canEdit && (
            <Menu
              label={t('core.checklist.actions', { name: list.name })}
              icon={<IconMore />}
              choices={[
                {
                  id: 'rename',
                  label: t('core.records.rename'),
                  icon: <IconPencil />,
                  onSelect: () => setRenaming(true),
                },
                { id: 'remove', label: t('core.checklist.remove'), icon: <IconTrash />, onSelect: remove },
              ]}
            />
          )}
        </div>
        {canCheck && items.length > 0 && <ProgressBar value={(done / items.length) * 100} />}
        {(done > 0 || described.length > 0) && (
          <div className={`flex flex-wrap gap-x-4 text-[13px] ${MUTED}`}>
            {done > 0 && (
              <button type="button" className={QUIET} onClick={() => setHidesDone(!hidesDone)}>
                {hidesDone ? t('core.checklist.show_done', { count: items.length }) : t('core.checklist.hide_done')}
              </button>
            )}
            {described.length > 0 && (
              <button type="button" className={QUIET} onClick={() => setOpen(allOpen ? [] : described)}>
                {allOpen ? t('core.checklist.close_all') : t('core.checklist.open_all')}
              </button>
            )}
          </div>
        )}
      </div>
      <ul ref={rows}>
        {visible.map((item) => {
          const writes = editing?.id === item.id ? editing.what : undefined;
          const shown = writes === 'about' || (!!item.about && open.includes(item.id));

          return (
            <li
              key={item.id}
              data-id={item.id}
              className={`border-t border-[var(--border-subtle)] ps-2 pe-3 ${dragged?.id === item.id ? 'bg-[var(--surface-subtle)]' : ''}`}
            >
              <div className="flex items-start gap-1.5 py-1.5 text-sm">
                {canEdit ? (
                  <button
                    type="button"
                    aria-label={t('core.checklist.move', { text: item.text })}
                    title={t('core.checklist.drag')}
                    onPointerDown={(event) => grab(event, item)}
                    onKeyDown={(event) => {
                      if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
                      event.preventDefault();
                      step(item, event.key === 'ArrowUp' ? -1 : 1);
                    }}
                    className={`inline-flex h-9 w-6 shrink-0 cursor-grab touch-none items-center justify-center rounded focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] active:cursor-grabbing max-md:h-10 max-md:w-8 ${MUTED}`}
                  >
                    <IconGrip />
                  </button>
                ) : (
                  <span className="w-2" />
                )}
                {canCheck || !canEdit ? (
                  <label className="inline-flex size-9 shrink-0 items-center justify-center max-md:size-10">
                    <input
                      type="checkbox"
                      aria-label={item.text}
                      disabled={!canCheck}
                      checked={!!item.by}
                      onChange={(event) => run({ op: 'item_check', item: item.id, on: event.target.checked })}
                      className="size-[18px] accent-[var(--accent-solid)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
                    />
                  </label>
                ) : null}
                <span className="min-w-0 flex-1 py-2">
                  {writes === 'text' ? (
                    <LineInput
                      label={t('core.checklist.item_text')}
                      value={item.text}
                      max={MAX_TEXT}
                      className="-my-1 w-full"
                      onDone={(value) => edit(item, { text: value })}
                    />
                  ) : (
                    <button
                      type="button"
                      disabled={!canEdit}
                      onClick={() => setEditing({ id: item.id, what: 'text' })}
                      className={`max-w-full rounded text-start break-words focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] ${item.by ? `line-through ${MUTED}` : ''}`}
                    >
                      <bdi>{item.text}</bdi>
                    </button>
                  )}
                  {item.by && (
                    <bdi className={`block text-xs ${MUTED}`}>{t('core.checklist.done_by', { name: item.by })}</bdi>
                  )}
                </span>
                {item.about && (
                  <IconButton
                    className="mt-0.5"
                    label={shown ? t('core.checklist.close_about') : t('core.checklist.open_about')}
                    onClick={() => toggle(item.id)}
                  >
                    {shown ? <IconChevronUp /> : <IconText />}
                  </IconButton>
                )}
                {canEdit && (
                  <Menu
                    className="mt-0.5 has-[[aria-expanded=true]]:z-20"
                    label={t('core.checklist.actions', { name: item.text })}
                    icon={<IconMore />}
                    choices={[
                      {
                        id: 'about',
                        label: item.about ? t('core.checklist.edit_about') : t('core.checklist.add_about'),
                        icon: <IconText />,
                        onSelect: () => setEditing({ id: item.id, what: 'about' }),
                      },
                      {
                        id: 'up',
                        label: t('core.checklist.move_up'),
                        icon: <IconChevronUp />,
                        onSelect: () => step(item, -1),
                      },
                      {
                        id: 'down',
                        label: t('core.checklist.move_down'),
                        icon: <IconChevronDown />,
                        onSelect: () => step(item, 1),
                      },
                      {
                        id: 'remove',
                        label: t('core.records.delete'),
                        icon: <IconTrash />,
                        onSelect: () =>
                          run(
                            { op: 'item_remove', item: item.id },
                            {
                              text: t('core.checklist.item_removed', { name: item.text }),
                              change: {
                                op: 'item_restore',
                                item: item.id,
                                list: list.id,
                                was: item,
                                at: saved.indexOf(item),
                              },
                            },
                          ),
                      },
                    ]}
                  />
                )}
              </div>
              {shown && (
                <div className="ps-[4.5rem] pe-2 pb-3 text-[13px] max-md:ps-12">
                  {writes === 'about' ? (
                    <AboutInput
                      value={item.about ?? ''}
                      onSave={(about) => {
                        edit(item, { about });
                        if (!open.includes(item.id)) setOpen([...open, item.id]);
                      }}
                      onCancel={() => setEditing(undefined)}
                    />
                  ) : (
                    <p dir="auto" className={`max-w-[65ch] break-words whitespace-pre-line ${MUTED}`}>
                      {item.about}
                    </p>
                  )}
                </div>
              )}
            </li>
          );
        })}
      </ul>
      {hidesDone && visible.length === 0 && (
        <p className={`border-t border-[var(--border-subtle)] px-5 py-4 text-sm ${MUTED}`}>
          {t('core.checklist.all_done')}
        </p>
      )}
      {canEdit && (
        <div className="space-y-2 border-t border-[var(--border-subtle)] px-5 py-3">
          <div className="flex items-center gap-2">
            <input
              aria-label={t('core.checklist.new_item_in', { name: list.name })}
              placeholder={t('core.checklist.new_item')}
              autoComplete="off"
              maxLength={MAX_TEXT}
              value={text}
              onChange={(event) => setText(event.target.value)}
              onKeyDown={onEnter(() => add(linesOf(text)))}
              onPaste={(event) => {
                const lines = linesOf(event.clipboardData.getData('text'));
                if (lines.length < 2) return;
                event.preventDefault();
                add([...linesOf(text), ...lines]);
              }}
              className={`flex-1 ${INPUT}`}
            />
            <Button disabled={!text.trim()} onClick={() => add(linesOf(text))}>
              {t('core.form.add_tag')}
            </Button>
          </div>
          {tooLong && (
            <p role="alert" className="text-xs text-[var(--status-danger)]">
              {t('core.checklist.too_long', { items: MAX_ITEMS, characters: MAX_TEXT })}
            </p>
          )}
        </div>
      )}
      <p role="status" className="sr-only">
        {said}
      </p>
    </section>
  );
}

interface LineInputProps {
  label: string;
  value: string;
  max: number;
  className: string;
  /** Receives the text, or nothing after Escape. */
  onDone: (value: string) => void;
}

/** A text that someone changes where it is. */
function LineInput({ label, value, max, className, onDone }: LineInputProps): ReactNode {
  const [text, setText] = useState(value);
  const ended = useRef(false);
  const end = (result: string) => {
    if (!ended.current) onDone(result);
    ended.current = true;
  };

  return (
    <input
      autoFocus
      aria-label={label}
      autoComplete="off"
      maxLength={max}
      value={text}
      onChange={(event) => setText(event.target.value)}
      onBlur={() => end(text.trim())}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          // A drawer around it would close with the same key.
          event.preventDefault();
          event.stopPropagation();
          end('');
        } else onEnter(() => end(text.trim()))(event);
      }}
      className={`${INPUT} py-1 ${className}`}
    />
  );
}

function AboutInput({
  value,
  onSave,
  onCancel,
}: {
  value: string;
  onSave: (about: string) => void;
  onCancel: () => void;
}) {
  const [about, setAbout] = useState(value);

  return (
    <div className="space-y-2">
      <textarea
        autoFocus
        aria-label={t('core.checklist.item_about')}
        rows={3}
        maxLength={MAX_ABOUT}
        value={about}
        onChange={(event) => setAbout(event.target.value)}
        className={`w-full ${INPUT}`}
      />
      <div className="flex gap-2">
        <Button onClick={() => onSave(about.trim())}>{t('core.records.save')}</Button>
        <Button variant="ghost" onClick={onCancel}>
          {t('core.form.cancel')}
        </Button>
      </div>
    </div>
  );
}
