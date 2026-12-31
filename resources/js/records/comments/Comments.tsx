import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import type { RequestPayload } from '@inertiajs/core';
import { Avatar, Button, TalkField, draftOf, moduleText, t, type TalkCircle } from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { CARD, H2, MUTED } from '../look';
import { inTurn } from '../queue';
import { TONES } from '../RecordCell';
import { Entry, type Shared } from './Entry';
import { arrivals, callTo, folded, type Comment, type Talk } from './talk';

export const PATH = '/app/comments';
/** What a change to a comment brings back. */
const FRESH = ['talk', 'record', 'status', 'offer', 'errors', 'unread'];
const MORE = 100;
// How long a comment that has just arrived stands out.
const LIT = 4_000;

type Data = RequestPayload;

interface CommentsProps {
  talk: Talk;
  /** Shows its name, which a tab already has. */
  titled?: boolean;
  /** In place of its name. */
  head?: ReactNode;
  /** Where a comment becomes a part of the record. */
  partsAt?: string;
}

/** The conversations of a record, and what the person does with them, however the page shows them. */
export function useTalk(talk: Talk, partsAt?: string) {
  const { user } = usePage<SharedProps>().props;
  const { comments, me, focus } = talk;
  const [circle, setCircle] = useState<TalkCircle>();
  const [error, setError] = useState<string>();
  const [said, setSaid] = useState('');
  // The fields that have something not sent, and the comments that wait for them.
  const [writing, setWriting] = useState<string[]>([]);
  const [held, setHeld] = useState<Comment[]>([]);
  const [lit, setLit] = useState<string[]>([]);
  // How each answer that someone is writing starts, by its conversation.
  const [answers, setAnswers] = useState<Record<string, string>>(() =>
    Object.fromEntries(
      comments.filter(({ id, root }) => !root && draftOf(`${me}/answer/${id}`)).map(({ id }) => [id, '']),
    ),
  );
  const before = useRef(comments);
  const open = useRef(new Map<string, Comment>());
  const busy = writing.length > 0;

  // A comment that arrives while someone writes waits, so that the field does not move under their fingers.
  useLayoutEffect(() => {
    const came = arrivals(before.current, comments, me);
    before.current = comments;
    setHeld((now) => now.filter(({ id }) => comments.some((one) => one.id === id)));
    if (came.length === 0) return;
    setSaid(t('core.comments.of', { name: came[0].name }));
    if (busy) setHeld((now) => [...now, ...came]);
    else setLit(came.map(({ id }) => id));
  }, [comments]);
  const show = () => {
    setLit(held.map(({ id }) => id));
    setHeld([]);
  };
  useEffect(() => {
    if (!busy && held.length > 0) show();
  }, [busy]);
  useEffect(() => {
    if (lit.length === 0) return;
    const timer = setTimeout(() => setLit([]), LIT);

    return () => clearTimeout(timer);
  }, [lit]);
  useEffect(() => {
    if (!focus) return;
    setLit([focus]);
    // The page goes to its top after a visit, and only then to the comment.
    const timer = setTimeout(
      () => document.getElementById(`comment-${focus}`)?.scrollIntoView({ block: 'center' }),
      60,
    );

    return () => clearTimeout(timer);
  }, [focus]);

  const send = (method: 'post' | 'put' | 'delete', address: string, data: Data = {}, only: string[] = FRESH) =>
    new Promise<string | undefined>((answer) => {
      const failed = () => {
        answer(t('core.comments.failed'));

        return false;
      };
      setError(undefined);
      inTurn((done) =>
        router.visit(address, {
          method,
          data,
          only,
          preserveScroll: true,
          preserveState: true,
          onSuccess: () => answer(undefined),
          onError: (errors) => answer(errors.comment ?? Object.values(errors)[0]),
          onHttpException: failed,
          onNetworkError: failed,
          onFinish: () => {
            done();
            failed(); // Only for a visit that nothing above answered.
          },
        }),
      );
    });
  const findCircle = () => {
    const address = `${PATH}/people?${new URLSearchParams({ key: talk.key, id: talk.id })}`;
    fetch(address, { headers: { Accept: 'application/json' } })
      .then(async (response) => {
        if (response.ok) setCircle((await response.json()) as TalkCircle);
      })
      .catch(() => undefined); // The list of people comes the next time that someone starts to write.
  };
  const setBusy = (id: string, now: boolean) =>
    setWriting((ids) => (ids.includes(id) === now ? ids : now ? [...ids, id] : ids.filter((one) => one !== id)));
  const close = (root: string) => setAnswers(({ [root]: _, ...rest }) => rest);

  const visible = comments.filter(({ id }) => !held.some((one) => one.id === id));
  const roots = visible.filter(({ root }) => !root);
  for (const root of roots) if (root.id in answers) open.current.set(root.id, root);
  // Someone deleted the conversation while the person writes in it: the text stays until they decide.
  for (const id of Object.keys(answers)) {
    const root = open.current.get(id);
    if (root && !roots.some((one) => one.id === id)) roots.push({ ...root, gone: true, text: '' });
  }
  roots.sort((a, b) => (a.id < b.id ? -1 : 1));

  const field = {
    me,
    circle,
    crowd: moduleText(`${talk.texts}talk_all`),
    thing: moduleText(`${talk.texts}talk_this`),
    onStart: findCircle,
  };
  const shared: Shared = {
    talk,
    field,
    timeZone: user.timeZone,
    onBusy: setBusy,
    onEdit: (one, text) => send('put', `${PATH}/${one.id}`, { text }),
    onAware: (one, aware) => void send('put', `${PATH}/${one.id}/aware`, { aware }).then(setError),
    onDelete: (one) => void send('delete', `${PATH}/${one.id}`).then(setError),
    onPart: partsAt
      ? (values) => void send('post', partsAt, { values }, [...FRESH, 'about', 'children']).then(setError)
      : undefined,
  };

  return {
    user,
    comments,
    visible,
    roots,
    answers,
    lit,
    said,
    held,
    error,
    show,
    field,
    shared,
    send,
    setBusy,
    /** Opens the field that answers a conversation, or someone in it. */
    answer: (root: string, to?: Comment) =>
      setAnswers((now) => ({ ...now, [root]: to && to.author !== me ? callTo(to) : '' })),
    close,
    setError,
    more: () => router.reload({ only: ['talk'], data: { talk: comments.filter(({ root }) => !root).length + MORE } }),
  };
}

export type Talking = ReturnType<typeof useTalk>;

/** The answers of a conversation, and the field for another one. */
export function Answers({
  talk,
  talking,
  root,
  locked,
}: {
  talk: Talk;
  talking: Talking;
  root: Comment;
  locked?: boolean;
}) {
  const { visible, answers, shared, field, lit, send, setBusy, answer, close } = talking;
  const replies = visible.filter((one) => one.root === root.id);
  const answering = root.id in answers;
  const id = `${talk.me}/answer/${root.id}`;
  if (replies.length === 0 && !answering) return null;

  return (
    <ul className="space-y-1 ps-6 md:ps-10">
      {replies.map((one) => (
        <li key={one.id}>
          <Entry
            {...shared}
            one={one}
            lit={lit.includes(one.id)}
            locked={locked}
            onAnswer={locked ? undefined : () => answer(root.id, one)}
          />
        </li>
      ))}
      {answering && (
        <li className="pt-1">
          <TalkField
            {...field}
            id={id}
            label={t('core.comments.answer_hint')}
            hint={t('core.comments.answer_hint')}
            send={t('core.comments.answer')}
            start={answers[root.id]}
            autoFocus
            onWriting={(now) => setBusy(id, now)}
            onCancel={() => close(root.id)}
            onSend={async (text) => {
              const wrong = await send('post', PATH, { key: talk.key, id: talk.id, root: root.id, text });
              if (!wrong) close(root.id);

              return wrong;
            }}
          />
        </li>
      )}
    </ul>
  );
}

/** What the team writes about a record: conversations of one level, the oldest first. */
export function Comments({ talk, titled, head, partsAt }: CommentsProps) {
  const talking = useTalk(talk, partsAt);
  const { user, comments, roots, lit, said, held, error, show, field, shared, send, setBusy, answer, more } = talking;
  const { me } = talk;
  const [all, setAll] = useState(false);
  const hidden = all ? 0 : folded(roots, comments, talk.focus);
  const earlier = hidden + talk.earlier;

  return (
    <section aria-label={t('core.comments.title')} className={`${CARD} text-start`}>
      <p aria-live="polite" className="sr-only">
        {said}
      </p>
      {head}
      {titled && (
        <div className="flex items-center gap-2 p-5 pb-3">
          <h2 className={`flex-1 ${H2}`}>{t('core.comments.title')}</h2>
          {talk.count > 0 && <span className={`text-xs tabular-nums ${MUTED}`}>{talk.count}</span>}
        </div>
      )}
      {roots.length === 0 && (
        <p className={`max-w-[65ch] px-5 pb-4 text-sm ${MUTED} ${titled ? '' : 'pt-5'}`}>
          {t('core.comments.empty_help', { this: field.thing })}
        </p>
      )}
      {earlier > 0 && (
        <div className={`px-5 pb-3 ${titled ? '' : 'pt-3'}`}>
          <Button
            variant="ghost"
            className="-ms-3"
            onClick={() => {
              setAll(true);
              if (talk.earlier > 0) more();
            }}
          >
            {t('core.comments.earlier', { count: earlier })}
          </Button>
        </div>
      )}
      {roots.length > 0 && (
        <ul
          className={`divide-y divide-[var(--border-subtle)] ${titled || earlier > 0 ? 'border-t border-[var(--border-subtle)]' : ''}`}
        >
          {roots.slice(hidden).map((root) => (
            <li key={root.id} className="space-y-1 px-3 py-3 md:px-5">
              <Entry {...shared} one={root} lit={lit.includes(root.id)} onAnswer={() => answer(root.id)} />
              <Answers talk={talk} talking={talking} root={root} />
            </li>
          ))}
        </ul>
      )}
      <div className="space-y-2 border-t border-[var(--border-subtle)] p-3 md:p-5">
        {error && (
          <p role="alert" className={`text-sm ${TONES.danger}`}>
            {error}
          </p>
        )}
        {held.length > 0 && (
          <Button onClick={show}>
            {held.length === 1
              ? t('core.comments.new_from', { name: held[0].name.split(' ')[0] })
              : t('core.comments.new_many', { count: held.length })}
          </Button>
        )}
        <div className="flex items-start gap-3">
          <span className="pt-1.5 max-md:hidden">
            <Avatar name={user.name} team />
          </span>
          <div className="min-w-0 flex-1">
            <TalkField
              {...field}
              id={`${me}/${talk.key}/${talk.id}`}
              label={t('core.comments.new_label')}
              hint={t('core.comments.hint')}
              send={t('core.comments.send')}
              onWriting={(now) => setBusy('new', now)}
              onSend={(text) => send('post', PATH, { key: talk.key, id: talk.id, root: '', text })}
            />
          </div>
        </div>
      </div>
    </section>
  );
}
