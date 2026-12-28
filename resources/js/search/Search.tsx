import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Avatar,
  Button,
  IconListTree,
  IconSearch,
  IconX,
  KEY,
  ModuleIcon,
  NavIcon,
  moduleText,
  t,
  type AgencyNavItem,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { optionText } from '../records/types';
import { fits, hintOf, listOf, listWith, marked, placeOf, wordsOf, type Found, type Hit } from './search';
import { useSearch } from './useSearch';

const MAX_LENGTH = 100;

interface SearchProps {
  /** The pages of the menu, to go to one of them. */
  pages: AgencyNavItem[];
  onClose: () => void;
}

interface Line {
  id: string;
  href: string;
  /** Without a second line, such as a page. */
  short?: boolean;
  content: ReactNode;
}

/** The search of the whole system. The server decides what the person may find. */
export function Search({ pages, onClose }: SearchProps) {
  const { searched, user } = usePage<SharedProps>().props;
  const box = useRef<HTMLDialogElement>(null);
  const [text, setText] = useState('');
  const [at, setAt] = useState(0);
  // Someone who types fast presses Enter before the answer comes.
  const eager = useRef(false);
  const { ready, waiting, found, failed, empty, retry } = useSearch(text, 'names');
  const texts = useSearch(text, 'texts');
  const words = wordsOf(text);
  const missing = found.filter((one) => one.failed);

  useEffect(() => {
    const dialog = box.current;
    dialog?.showModal();

    return () => dialog?.close();
  }, []);

  const groups: { name: string; lines: Line[] }[] = found
    .filter((one) => one.hits.length > 0)
    .map((one) => ({
      name: moduleText(one.title),
      lines: [
        ...one.hits.map((hit) => ({
          id: hit.id,
          href: placeOf(one, hit),
          content: <HitLine of={one} hit={hit} words={words} />,
        })),
        ...(one.total > one.hits.length
          ? [
              {
                id: `all-${one.key}`,
                href: listWith(one, text),
                short: true,
                content: (
                  <span className={`ps-10 text-sm ${MUTED}`}>
                    {t('core.search.see_all', { count: one.total, kind: moduleText(one.title) })}
                  </span>
                ),
              },
            ]
          : []),
      ],
    }));
  const places = pages.filter((page) => fits(page.label, words));
  if (places.length > 0) {
    groups.push({
      name: t('core.search.go_to'),
      lines: places.map((page) => ({
        id: `page-${page.id}`,
        href: page.href,
        short: true,
        content: (
          <>
            <span className={`inline-flex size-7 shrink-0 items-center justify-center ${MUTED}`}>
              <NavIcon name={page.icon} />
            </span>
            <span className="min-w-0 truncate text-sm">
              <Marked text={page.label} words={words} />
            </span>
          </>
        ),
      })),
    });
  }
  // What was written has less to do with what the person wants than a name, so it comes last. It also
  // arrives last, and must not move what the person is choosing.
  // Those of the text before leave as soon as the names are of this one.
  const inTexts = texts.waiting && !waiting ? [] : texts.found;
  const inside = inTexts.flatMap((one) => one.hits.map((hit) => ({ one, hit })));
  if (inside.length > 0) {
    groups.push({
      name: t('core.search.in_texts'),
      lines: inside.map(({ one, hit }) => ({
        id: `${hit.in}-${hit.id}`,
        href: placeOf(one, hit),
        content: <HitLine of={one} hit={hit} words={words} />,
      })),
    });
  }
  const lines = groups.flatMap((group) => group.lines);
  const chosen = Math.min(at, lines.length - 1);
  const textsFailed = texts.failed || texts.found.some((one) => one.failed);
  const nothing =
    ready && !waiting && !texts.waiting && !failed && !textsFailed && lines.length === 0 && missing.length === 0;

  const open = (line?: Line) => {
    if (!line) return;
    onClose();
    router.visit(line.href);
  };
  useEffect(() => {
    if (waiting) return;
    if (eager.current && found.some((one) => one.hits.length > 0)) open(lines[0]);
    eager.current = false;
  }, [waiting]);

  const press = (event: KeyboardEvent) => {
    if (event.nativeEvent.isComposing) return;
    if (event.key === 'Enter') {
      event.preventDefault();
      if (waiting) eager.current = true;
      else open(lines[chosen]);
    } else if ((event.key === 'ArrowDown' || event.key === 'ArrowUp') && lines.length > 0) {
      event.preventDefault();
      const next = (chosen + (event.key === 'ArrowDown' ? 1 : -1) + lines.length) % lines.length;
      setAt(next);
      document.getElementById(`hit-${lines[next].id}`)?.scrollIntoView({ block: 'nearest' });
    }
  };

  const hint = hintOf(searched);
  const listed = !empty && lines.length > 0;

  return (
    <dialog
      ref={box}
      aria-label={t('core.search.title')}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => event.target === event.currentTarget && onClose()}
      className="palette w-[640px] max-w-[calc(100vw-2rem)] rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-elevated)] text-start text-[var(--text-primary)] shadow-[var(--shadow-lg)] max-md:h-dvh max-md:max-h-none max-md:w-full max-md:max-w-none max-md:rounded-none max-md:border-0"
    >
      <div className="flex max-h-[min(34rem,80vh)] flex-col max-md:h-full max-md:max-h-none">
        <div className="flex shrink-0 items-center gap-3 border-b border-[var(--border-subtle)] ps-4 pe-2">
          <IconSearch className={`size-[18px] shrink-0 ${MUTED}`} />
          <input
            autoFocus
            role="combobox"
            aria-autocomplete="list"
            aria-expanded={listed}
            aria-controls={listed ? 'hits' : undefined}
            aria-activedescendant={listed ? `hit-${lines[chosen].id}` : undefined}
            aria-label={hint}
            placeholder={hint}
            autoComplete="off"
            spellCheck={false}
            enterKeyHint="go"
            maxLength={MAX_LENGTH}
            value={text}
            onChange={(event) => {
              setText(event.target.value);
              setAt(0);
              eager.current = false;
            }}
            onKeyDown={press}
            className="h-13 min-w-0 flex-1 bg-transparent text-[15px] placeholder:text-[var(--text-secondary)]"
          />
          <button
            type="button"
            aria-label={t('core.search.close')}
            onClick={onClose}
            className={`inline-flex size-9 items-center justify-center rounded-md hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:size-11 ${MUTED}`}
          >
            <IconX />
          </button>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-2">
          {empty ? (
            <Searching />
          ) : (
            listed && (
              <div id="hits" role="listbox" aria-label={t('core.search.results')} aria-busy={waiting}>
                {groups.map((group) => (
                  <div key={group.name} role="group" aria-label={group.name}>
                    <p aria-hidden="true" className={`px-3 pt-3 pb-1 text-xs font-medium ${MUTED}`}>
                      {group.name}
                    </p>
                    {group.lines.map((line) => (
                      <div
                        key={line.id}
                        id={`hit-${line.id}`}
                        role="option"
                        aria-selected={line === lines[chosen]}
                        onMouseMove={() => setAt(lines.indexOf(line))}
                        onClick={() => open(line)}
                        className={`flex cursor-pointer items-center gap-3 rounded-md px-3 text-start max-md:min-h-14 ${line.short ? 'min-h-10' : 'min-h-12 py-1.5'} ${
                          line === lines[chosen] ? 'bg-[var(--accent-soft)] [&_*]:text-[var(--text-primary)]' : ''
                        }`}
                      >
                        {line.content}
                      </div>
                    ))}
                  </div>
                ))}
              </div>
            )
          )}
          {texts.waiting && !waiting && (
            <p role="status" className={`px-3 pt-2 pb-1 text-xs ${MUTED}`}>
              {t('core.search.searching_texts')}
            </p>
          )}
          {inTexts.some((one) => one.more) && (
            <p className={`px-3 pt-2 pb-1 text-xs ${MUTED}`}>{t('core.search.more_texts')}</p>
          )}
          {nothing && (
            <div role="status" className="px-6 py-10 text-center text-sm">
              <p className="font-medium break-words">{t('core.search.none', { text: text.trim() })}</p>
              <p className={`mt-1 ${MUTED}`}>
                {user.canSeeClients ? t('core.search.none_help_clients') : t('core.search.none_help')}
              </p>
            </div>
          )}
          {!ready && words.length > 0 && lines.length === 0 && (
            <p className={`px-3 py-6 text-center text-sm ${MUTED}`}>{t('core.search.one_more')}</p>
          )}
        </div>

        {(failed || missing.length > 0 || textsFailed) && !waiting && !texts.waiting && (
          <div
            role="status"
            className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t border-[var(--border-subtle)] px-4 py-2.5 text-sm"
          >
            <span>
              {failed
                ? t('core.search.failed')
                : missing.length > 0
                  ? t('core.search.missing', { kinds: listOf(missing.map((one) => one.title)) })
                  : t('core.search.texts_failed')}
            </span>
            <Button
              onClick={() => {
                retry();
                texts.retry();
              }}
            >{t('core.search.retry')}</Button>
          </div>
        )}
        <p
          aria-hidden="true"
          className={`flex shrink-0 items-center gap-4 border-t border-[var(--border-subtle)] px-4 py-2 text-xs max-md:hidden ${MUTED}`}
        >
          <span>
            <kbd className={KEY}>↑</kbd> <kbd className={KEY}>↓</kbd> {t('core.search.key_choose')}
          </span>
          <span>
            <kbd className={KEY}>Enter</kbd> {t('core.search.key_open')}
          </span>
          <span>
            <kbd className={KEY}>Esc</kbd> {t('core.search.key_close')}
          </span>
        </p>
      </div>
    </dialog>
  );
}

function HitLine({ of, hit, words }: { of: Found; hit: Hit; words: string[] }) {
  const about = hit.within ? t('core.search.within', { name: hit.within }) : (hit.about ?? []).join(', ');

  return (
    <>
      {of.key === 'core.client' ? (
        <Avatar name={hit.title} image={hit.logo} square />
      ) : (
        <span
          className={`inline-flex size-7 shrink-0 items-center justify-center rounded-[6px] border border-[var(--border-subtle)] ${MUTED}`}
        >
          {hit.within ? <IconListTree className="size-4" /> : <ModuleIcon name={of.icon} className="size-4" />}
        </span>
      )}
      <span className="min-w-0 flex-1">
        <bdi className={`block truncate text-sm ${hit.muted ? MUTED : ''}`}>
          <Marked text={hit.title} words={words} />
        </bdi>
        {(hit.code || about) && (
          <span className={`block truncate text-xs tabular-nums ${MUTED}`}>
            {hit.code && (
              <bdi className="font-mono">
                <Marked text={hit.code} words={words} />
              </bdi>
            )}
            {hit.code && about && ' · '}
            <bdi>{about}</bdi>
          </span>
        )}
        {hit.in && (
          <span className={`mt-0.5 line-clamp-2 block text-xs ${MUTED}`}>
            <span className="font-medium">{moduleText(hit.in)}</span>
            {': '}
            <bdi>
              <Marked text={hit.excerpt ?? ''} words={words} />
            </bdi>
          </span>
        )}
      </span>
      {hit.status && <span className={`shrink-0 text-xs ${MUTED}`}>{optionText(hit.status)}</span>}
    </>
  );
}

function Marked({ text, words }: { text: string; words: string[] }) {
  return marked(text, words).map((part, index) =>
    part.on ? (
      <mark
        key={index}
        className="bg-transparent font-semibold text-[var(--text-primary)] underline decoration-[var(--text-tertiary)] underline-offset-2"
      >
        {part.text}
      </mark>
    ) : (
      part.text
    ),
  );
}

function Searching() {
  return (
    <div role="status" className="space-y-3 px-3 py-4">
      <span className="sr-only">{t('core.search.searching')}</span>
      {['w-3/4', 'w-1/2', 'w-2/3'].map((width) => (
        <div key={width} aria-hidden="true" className="flex items-center gap-3">
          <span className="size-7 rounded-[6px] bg-[var(--surface-subtle)]" />
          <span className={`h-3.5 rounded bg-[var(--surface-subtle)] ${width}`} />
        </div>
      ))}
    </div>
  );
}
