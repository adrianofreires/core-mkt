import { useEffect, useState, type ReactNode } from 'react';
import {
  Avatar,
  IconCheck,
  IconLink,
  IconListTree,
  IconMore,
  IconPencil,
  IconTrash,
  Menu,
  RichText,
  TalkField,
  currentLocale,
  draftOf,
  formatDateTime,
  t,
  type TalkFieldProps,
} from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { linkTo, partOf, stamp, type Comment, type Talk } from './talk';

/** What every comment of a record needs. */
export interface Shared {
  talk: Talk;
  field: Pick<TalkFieldProps, 'me' | 'circle' | 'crowd' | 'thing' | 'onStart'>;
  timeZone: string;
  onBusy: (id: string, busy: boolean) => void;
  onEdit: (one: Comment, text: string) => Promise<string | undefined>;
  onAware: (one: Comment, aware: boolean) => void;
  onDelete: (one: Comment) => void;
  /** Absent where a comment cannot become a part. */
  onPart?: (values: Record<string, string[]>) => void;
}

interface EntryProps extends Shared {
  one: Comment;
  lit: boolean;
  onAnswer?: () => void;
  /** In place of the picture of who wrote it, such as the number of a comment about an image. */
  badge?: ReactNode;
  /** Below the name. */
  about?: ReactNode;
  /** Beside the button that answers it. */
  acts?: ReactNode;
  /** Nobody changes it any more. */
  locked?: boolean;
}

export const ACTION = `inline-flex min-h-7 items-center rounded text-xs underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10 ${MUTED}`;
// How long the answer to a copy shows.
const SAID = 4_000;

/** One comment, and what the person may do with it. */
export function Entry({
  talk,
  field,
  timeZone,
  one,
  lit,
  onAnswer,
  onBusy,
  onEdit,
  onAware,
  onDelete,
  onPart,
  badge,
  about,
  acts,
  locked,
}: EntryProps) {
  const draft = `${talk.me}/edit/${one.id}`;
  const [editing, setEditing] = useState(!!draftOf(draft));
  const [copied, setCopied] = useState('');
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(''), SAID);

    return () => clearTimeout(timer);
  }, [copied]);

  if (one.gone) {
    return (
      <p id={`comment-${one.id}`} className={`py-1 text-sm ${MUTED}`}>
        {t('core.comments.gone')}
      </p>
    );
  }

  const own = one.author === talk.me;
  const aware = one.aware ?? [];
  const noted = aware.some(({ id }) => id === talk.me);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(new URL(linkTo(talk, one.id), location.href).href);
      setCopied(t('core.comments.copied'));
    } catch {
      setCopied(t('core.comments.not_copied'));
    }
  };

  return (
    <article
      id={`comment-${one.id}`}
      aria-label={t('core.comments.of', { name: one.name })}
      className={`-mx-2 flex items-start gap-3 rounded-md px-2 py-1.5 transition-colors duration-700 motion-reduce:transition-none ${lit ? 'bg-[var(--accent-soft)]' : ''}`}
    >
      <span className="pt-0.5">{badge ?? <Avatar name={one.name} team />}</span>
      <div className="min-w-0 flex-1">
        <div className="flex items-start gap-2">
          <p className="min-w-0 flex-1 pt-1 text-sm break-words">
            <bdi className="font-medium">{one.name}</bdi>{' '}
            <span className={`text-xs tabular-nums ${MUTED}`}>
              <time dateTime={one.at}>{stamp(one.at, timeZone, currentLocale())}</time>
              {one.edited && (
                <span
                  title={t('core.comments.edited_at', {
                    when: formatDateTime(new Date(one.edited), timeZone),
                  })}
                >
                  , {t('core.comments.edited')}
                </span>
              )}
            </span>
            {about && <span className={`block text-xs ${MUTED}`}>{about}</span>}
          </p>
          {!editing && (
            <Menu
              label={t('core.comments.options', { name: one.name })}
              icon={<IconMore />}
              className="has-[[aria-expanded=true]]:z-20"
              choices={[
                ...(own && !locked
                  ? [
                      {
                        id: 'edit',
                        label: t('core.comments.edit'),
                        icon: <IconPencil />,
                        onSelect: () => setEditing(true),
                      },
                    ]
                  : []),
                {
                  id: 'copy',
                  label: t('core.comments.copy'),
                  icon: <IconLink />,
                  onSelect: () => void copy(),
                },
                ...(onPart
                  ? [
                      {
                        id: 'part',
                        label: t('core.comments.part'),
                        icon: <IconListTree />,
                        onSelect: () => onPart(partOf(one)),
                      },
                    ]
                  : []),
                ...((own || talk.moderates) && !locked
                  ? [
                      {
                        id: 'delete',
                        label: t('core.comments.delete'),
                        icon: <IconTrash />,
                        onSelect: () => onDelete(one),
                      },
                    ]
                  : []),
              ]}
            />
          )}
        </div>
        {editing ? (
          <div className="pt-1">
            <TalkField
              {...field}
              id={draft}
              label={t('core.comments.edit_label')}
              hint=""
              send={t('core.comments.save')}
              start={one.text}
              autoFocus
              onWriting={(busy) => onBusy(draft, busy)}
              onCancel={() => setEditing(false)}
              onSend={async (text) => {
                const wrong = text === one.text ? undefined : await onEdit(one, text);
                if (!wrong) setEditing(false);

                return wrong;
              }}
            />
          </div>
        ) : (
          <>
            <RichText html={one.text} me={talk.me} />
            <div className="mt-0.5 flex flex-wrap items-center gap-x-4">
              {onAnswer && (
                <button type="button" className={ACTION} onClick={onAnswer}>
                  {t('core.comments.answer')}
                </button>
              )}
              {acts}
              {!own && (
                <button
                  type="button"
                  aria-pressed={noted}
                  className={`${ACTION} ${noted ? 'font-medium' : ''}`}
                  onClick={() => onAware(one, !noted)}
                >
                  {t('core.comments.aware')}
                </button>
              )}
              {aware.length > 0 && (
                <span className={`inline-flex min-w-0 items-center gap-1 text-xs ${MUTED}`}>
                  <IconCheck className="size-3.5 shrink-0" />
                  <span className={own ? '' : 'sr-only'}>{t('core.comments.aware_by')}</span>
                  <bdi className="min-w-0 break-words">
                    {aware
                      .map(({ id, name }) => (id === talk.me ? t('core.comments.you') : name.split(' ')[0]))
                      .join(', ')}
                  </bdi>
                </span>
              )}
              <span role="status" className={`text-xs ${MUTED}`}>
                {copied}
              </span>
            </div>
          </>
        )}
      </div>
    </article>
  );
}
