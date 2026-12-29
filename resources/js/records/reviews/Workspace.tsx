import { useEffect, useState, type ReactNode } from 'react';
import { Link } from '@inertiajs/react';
import {
  Button,
  IconArrow,
  IconCheck,
  IconDownload,
  IconEye,
  IconEyeOff,
  IconImage,
  IconLink,
  IconMessage,
  IconUndo,
  IconUpload,
  Menu,
  Notice,
  formatDateTime,
  formatList,
  formatNumber,
  moduleText,
  t,
  type MenuChoice,
} from '../../../../web/ui-kit';
import { preview } from '../../clients/PortalAccess';
import { copyWhenReady } from '../../clients/vault';
import { useTalk } from '../comments/Comments';
import type { Comment, Talk } from '../comments/talk';
import { useHold } from '../fresh';
import { CARD, H2, MUTED } from '../look';
import type { Entry } from '../types';
import {
  ClientSide,
  LinkDialog,
  HeardBy,
  OutState,
  RegisterDialog,
  TakeBackDialog,
  linkOf,
  outNow,
  useAgency,
} from './ClientSide';
import { Compare } from './Compare';
import { ApproveDialog, ChangeDialog, DownloadDialog, ReopenDialog, decide } from './dialogs';
import { Composer, Notes } from './Notes';
import { Past } from './Past';
import { FOCUS, PLAIN_LINK } from './Picture';
import { isLocked, placeOf, threads, type ClientNote, type Place, type Review } from './review';
import { SendDrawer } from './SendDrawer';
import { Stage, isNarrow } from './Stage';
import { Strip } from './Strip';
import { VersionDrawer } from './VersionDrawer';

interface WorkspaceProps {
  address: string;
  title: string;
  texts: string;
  review: Review;
  talk: Talk;
  /** The changes to the record itself. */
  entries: Entry[];
  /** Goes back to the list, and what else the page has above. */
  above: ReactNode;
  /** The fields of the record. */
  details: ReactNode;
  brand?: ReactNode;
  more: MenuChoice[];
}

type Asks = '' | 'approve' | 'change' | 'version' | 'reopen' | 'download' | 'client' | 'register' | 'back';
type Side = 'notes' | 'client' | 'details' | 'past';

/** The review of a record: a version on one side, and on the other what people say and decide about it (ADR-04). */
export function Workspace(props: WorkspaceProps) {
  const { address, title, texts, review, talk, entries, above, details, brand, more } = props;
  const talking = useTalk(talk);
  const { user, roots } = talking;
  const sent = review.versions.filter(({ draft }) => !draft);
  const last = sent.at(-1);
  const draft = review.versions.find((one) => one.draft);
  const start = roots.find(({ id }) => id === talk.focus)?.version;
  const [seen, setSeen] = useState(start ?? last?.number);
  const [at, setAt] = useState(0);
  const [side, setSide] = useState<Side>(review.state === 'client_changes' && !talk.focus ? 'client' : 'notes');
  const [link, setLink] = useState<{ name: string; link: string }>();
  const [copied, setCopied] = useState('');
  const [place, setPlace] = useState<Place>();
  const [ready, setReady] = useState(false);
  const [active, setActive] = useState(talk.focus ?? '');
  const [asks, setAsks] = useState<Asks>('');
  const [compares, setCompares] = useState(false);
  const [showDone, setShowDone] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  useHold(!!place);
  const agency = useAgency().name;
  const { client } = review;
  const locked = isLocked(review);
  const out = outNow(review);

  const drop = () => {
    setPlace(undefined);
    setReady(false);
  };
  const go = (number?: number) => {
    setSeen(number);
    setAt(0);
    drop();
    setCompares(false);
  };
  useEffect(() => {
    if (last && last.number !== seen && !talk.focus) go(last.number);
  }, [last?.number]);
  // Another decision makes the message of the last one wrong.
  useEffect(() => {
    setError('');
    setCopied('');
  }, [review.state, review.version]);

  const version = sent.find(({ number }) => number === seen) ?? last ?? draft;
  const isLast = !!version && version.number === last?.number;
  const item = version?.items.at(at) ?? version?.items.at(0);
  const index = version?.items[at] ? at : 0;
  const { open, here } = threads(roots, version?.number ?? 0);
  const comments = !!version && isLast && !review.closed && !locked;
  const points = comments && item?.kind === 'image' && item.state === 'ready';

  const pick = (one: Comment | ClientNote) => {
    setActive(one.id);
    if (one.version !== seen) go(one.version);
    if (one.place?.slide !== undefined) setAt(one.place.slide);
  };
  // What shows over the image is the conversation of the open tab: that of the team never mixes with that of the client.
  const theirs = (client?.notes ?? []).filter((one) => one.version === version?.number);
  const shown =
    side === 'client'
      ? theirs.map((one) => ({ ...one, place: one.place ?? undefined }))
      : here.map(({ id, number, place: one, resolved }) => ({ id, number, place: one, resolved: !!resolved }));
  const copyLink = (contact: { id: string; name: string }) => {
    const name = contact.name.split(' ')[0];
    const coming = linkOf(address, contact.id);
    setError('');
    setCopied('');
    copyWhenReady(coming)
      .then(async (done) =>
        done ? setCopied(t('core.reviews.out_copied', { name })) : setLink({ name, link: await coming }),
      )
      .catch(() => setError(t('core.reviews.out_link_failed')));
  };
  const point = (next: Place | undefined, done: boolean) => {
    setPlace(next);
    setActive('');
    if (!next) return setReady(false);
    setSide('notes');
    // Drawing takes several lines, so the keyboard of a phone waits until somebody touches the field.
    if (!done || (next.marks && isNarrow())) return;
    setReady(true);
    // There the field covers the bottom of the screen, so the place that somebody touched moves up.
    const mark = document.querySelector('[data-new-place]');
    if (mark && isNarrow() && mark.getBoundingClientRect().bottom > window.innerHeight * 0.5)
      mark.scrollIntoView({ block: 'center' });
  };
  // A video or a PDF has no place inside it, and the comment is still about that file.
  const target =
    place ?? (item && item.kind !== 'image' && (version?.items.length ?? 0) > 1 ? { slide: index } : undefined);
  const approve = () => {
    if (open.length > 0) return setAsks('approve');
    setBusy(true);
    decide({ address, review }, { decision: 'approve' }, { onError: setError, onFinish: () => setBusy(false) });
  };

  const missing = review.reviewers.filter(({ approved }) => !approved);
  const approvals = review.reviewers.filter(({ approved }) => approved).map(({ name }) => name);
  const past = review.decisions.filter((one) => one.version === review.version);
  const asked = past.findLast(({ kind }) => kind === 'change');
  const approvedBy = past.slice(past.findLastIndex(({ kind }) => kind !== 'approve') + 1).map(({ by }) => by);
  const I = review.reviewers.find(({ id }) => id === talk.me);
  const state = review.closed ? (
    <p>{t('core.reviews.is_closed')}</p>
  ) : review.state === 'draft' ? (
    <p>{t('core.reviews.is_draft')}</p>
  ) : out ? (
    <OutState review={review} short={side === 'client'}>
      <HeardBy address={address} client={client!} timeZone={user.timeZone} />
    </OutState>
  ) : review.state === 'approved' ? (
    <p className="flex items-start gap-2">
      <IconCheck className="mt-0.5 size-4 shrink-0" />
      <span>
        {t('core.reviews.is_approved', { names: formatList(approvedBy), version: review.version })}
        {client?.sends && ` ${t('core.reviews.out_unseen')}`}
      </span>
    </p>
  ) : review.state === 'changes' && asked ? (
    <div className="space-y-1">
      <p>
        {asked.reasons.length > 0
          ? t('core.reviews.is_changes', { name: asked.by, reasons: formatList(asked.reasons) })
          : t('core.reviews.is_changes_only', { name: asked.by })}
      </p>
      {asked.message && <p className={`break-words whitespace-pre-line ${MUTED}`}>{asked.message}</p>}
    </div>
  ) : review.decides && !review.ownWork ? null : (
    <p>
      {review.ownWork && `${t('core.reviews.own_work')} `}
      {I?.approved && `${t('core.reviews.you_approved')} `}
      {review.needsAll &&
        approvals.length > 0 &&
        !I?.approved &&
        `${t('core.reviews.already', { names: formatList(approvals) })} `}
      {missing.length > 0 &&
        t(review.needsAll ? 'core.reviews.waits_all' : 'core.reviews.waits_one', {
          names: review.needsAll
            ? formatList(missing.map(({ name }) => name))
            : missing.map(({ name }) => name).join(', '),
          count: missing.length,
        })}
    </p>
  );

  const canDecide = review.decides && !review.ownWork;
  const links = (client?.registers ? client.missing : []).filter((one) => one.link);
  const sees = client?.path && client.id ? { client: client.id, path: client.path } : undefined;
  const see = (at: NonNullable<typeof sees>) =>
    preview(at.client, client?.missing.find((one) => one.sees)?.id ?? '', at.path);
  const bar =
    last && !isLast ? (
      <>
        <p className="w-full text-sm">{t('core.reviews.old_version', { version: version?.number ?? 0 })}</p>
        <Button className="min-h-11 flex-1" onClick={() => go(last.number)}>
          {t('core.reviews.go_to', { version: last.number })}
        </Button>
      </>
    ) : (
      <>
        {state && <div className="w-full text-sm">{state}</div>}
        {error && (
          <p role="alert" className="w-full text-sm text-[var(--status-danger)]">
            {error}
          </p>
        )}
        {copied && <Notice tone="positive">{copied}</Notice>}
        {canDecide && (
          <>
            <Button variant="primary" className="min-h-11 flex-1" disabled={busy} onClick={approve}>
              {t('core.reviews.approve')}
            </Button>
            <Button className="min-h-11 flex-1" onClick={() => setAsks('change')}>
              {t('core.reviews.ask_change')}
            </Button>
          </>
        )}
        {review.sends && review.tray && !canDecide && (
          <Button
            variant={review.state === 'review' ? 'secondary' : 'primary'}
            className="min-h-11 flex-1"
            onClick={() => setAsks('version')}
          >
            <IconUpload />
            {t(last ? 'core.reviews.send_version' : 'core.reviews.send_first', { version: review.version + 1 })}
          </Button>
        )}
        {client?.sends && (
          <Button variant="primary" className="min-h-11 flex-1" onClick={() => setAsks('client')}>
            <IconEye />
            {t('core.reviews.out_send')}
          </Button>
        )}
        {links[0] && (
          <Button className="min-h-11 flex-1" onClick={() => copyLink(links[0])}>
            <IconLink />
            {t('core.reviews.out_copy', { name: links[0].name.split(' ')[0] })}
          </Button>
        )}
        {review.state === 'client' && sees && (
          <Button className="min-h-11 flex-1" onClick={() => see(sees)}>
            {t('core.reviews.out_see')}
          </Button>
        )}
        {(review.state === 'approved' || review.state === 'client_approved') && !client?.sends && (
          <Button className="min-h-11 flex-1" onClick={() => setAsks('download')}>
            <IconDownload />
            {t('core.reviews.download')}
          </Button>
        )}
      </>
    );

  const choices: MenuChoice[] = [
    // Whoever decides has two buttons already, so sending goes here.
    ...(review.sends && review.tray && canDecide
      ? [
          {
            id: 'version',
            label: t('core.reviews.send_version', { version: review.version + 1 }),
            icon: <IconUpload />,
            onSelect: () => setAsks('version'),
          },
        ]
      : []),
    ...(locked && (client?.sends || (review.state !== 'approved' && review.state !== 'client_approved'))
      ? [
          {
            id: 'download',
            label: t('core.reviews.download'),
            icon: <IconDownload />,
            onSelect: () => setAsks('download'),
          },
        ]
      : []),
    ...links.slice(1).map((one) => ({
      id: `link-${one.id}`,
      label: t('core.reviews.out_copy', { name: one.name.split(' ')[0] }),
      icon: <IconLink />,
      onSelect: () => copyLink(one),
    })),
    ...(client?.registers && client.missing.length > 0
      ? [
          {
            id: 'register',
            label: t('core.reviews.register'),
            icon: <IconCheck />,
            onSelect: () => setAsks('register'),
          },
        ]
      : []),
    ...(client?.withdraws
      ? [{ id: 'back', label: t('core.reviews.out_take'), icon: <IconEyeOff />, onSelect: () => setAsks('back') }]
      : []),
    ...(review.reopens
      ? [{ id: 'reopen', label: t('core.reviews.reopen'), icon: <IconUndo />, onSelect: () => setAsks('reopen') }]
      : []),
    ...more,
  ];
  const other = sent.find(({ number }) => number === (version?.number ?? 0) - 1);
  const sides: [Side, string, number][] = [
    ['notes', t(client ? 'core.reviews.team' : 'core.comments.title'), open.length],
    ...(client && client.sendings.length > 0
      ? ([['client', t('core.reviews.client'), client.notes.filter(({ resolved }) => !resolved).length]] as [
          Side,
          string,
          number,
        ][])
      : []),
    ['details', t('core.reviews.details'), 0],
    ['past', t('core.reviews.past'), 0],
  ];

  return (
    <div className="space-y-4 text-start max-lg:pb-40">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
        {above}
        {review.waiting > 0 && review.next && (
          <span className="flex items-center gap-2">
            <span className={MUTED}>{moduleText(`${texts}review_waits`, { count: review.waiting })}</span>
            <Link href={review.next} className={`inline-flex items-center gap-1 ${PLAIN_LINK}`}>
              {t('core.reviews.next')}
              <IconArrow className="size-3.5 rtl:rotate-180" />
            </Link>
          </span>
        )}
        <span className="ms-auto flex flex-wrap items-center gap-2 max-sm:ms-0">
          {version && !version.draft && (
            <Menu
              label={t('core.reviews.versions')}
              text={
                <span className="text-sm font-medium">
                  {t('core.reviews.version', { version: version.number })}
                  {isLast && sent.length > 1 && (
                    <span className={`font-normal max-sm:hidden ${MUTED}`}>{t('core.reviews.newest')}</span>
                  )}
                </span>
              }
              choices={[...sent].reverse().map((one) => ({
                id: `${one.number}`,
                label: t('core.reviews.version_at', {
                  version: one.number,
                  when: formatDateTime(new Date(one.at), user.timeZone),
                }),
                checked: one === version,
                onSelect: () => go(one.number),
              }))}
            />
          )}
          {sent.length > 1 && (
            <Button
              aria-pressed={compares}
              onClick={() => {
                drop();
                setCompares(!compares);
              }}
            >
              {t('core.reviews.compare')}
            </Button>
          )}
          {brand}
          {choices.length > 0 && <Menu label={t('core.records.more')} choices={choices} />}
        </span>
      </div>
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 lg:grid-cols-[minmax(0,1fr)_360px]">
        <div className="min-w-0 space-y-4">
          {version?.draft && <p className={`text-sm ${MUTED}`}>{t('core.reviews.shows_draft')}</p>}
          {!version ? (
            <div className={`${CARD} space-y-3 px-5 py-14 text-center`}>
              <IconImage className="mx-auto size-6" />
              <p className="text-sm">{t('core.reviews.nothing')}</p>
            </div>
          ) : compares ? (
            <Compare
              key={version.number}
              before={other ?? sent[0]}
              after={other ? version : sent[1]}
              onClose={() => setCompares(false)}
            />
          ) : (
            <>
              {version.note && (
                <p className="text-sm break-words whitespace-pre-line">
                  <span className="font-medium">{t('core.reviews.note')}</span> {version.note}
                </p>
              )}
              <section
                aria-label={title}
                className="space-y-3 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-subtle)] p-4 max-sm:p-3"
              >
                {item ? (
                  <>
                    <Stage
                      item={item}
                      at={index}
                      comments={shown.filter(
                        ({ id, place: one, resolved }) =>
                          one?.slide === index && (!resolved || showDone || active === id),
                      )}
                      place={place}
                      onPlace={point}
                      active={active}
                      onPick={(id) => {
                        setActive(id);
                        if (side !== 'client') setSide('notes');
                      }}
                      can={points}
                    />
                    <Strip
                      items={version.items}
                      at={index}
                      onPick={(next) => {
                        setAt(next);
                        drop();
                      }}
                      count={(slide) =>
                        shown.filter(({ place: one, resolved }) => !resolved && one?.slide === slide).length
                      }
                    />
                    {comments && item.kind !== 'image' && (
                      <p className={`text-center text-xs ${MUTED}`}>{t('core.reviews.whole_file')}</p>
                    )}
                  </>
                ) : (
                  <p className={`py-6 text-center text-sm ${MUTED}`}>{t('core.reviews.only_text')}</p>
                )}
              </section>
              {version.caption && (
                <section aria-label={t('core.reviews.caption')} className={`${CARD} space-y-2 p-5 text-sm`}>
                  <div className="flex items-center justify-between gap-3">
                    <h2 className={H2}>{t('core.reviews.caption')}</h2>
                    {comments && (
                      <Button variant="ghost" onClick={() => point({ caption: true }, true)}>
                        <IconMessage />
                        {t('core.reviews.comment_caption')}
                      </Button>
                    )}
                  </div>
                  <p dir="auto" className="max-w-prose break-words whitespace-pre-line">
                    {version.caption}
                  </p>
                  <p className={`text-xs tabular-nums ${MUTED}`}>
                    {t('core.reviews.characters', { count: formatNumber([...version.caption].length) })}
                  </p>
                </section>
              )}
            </>
          )}
        </div>
        <aside
          className={`${CARD} lg:sticky lg:top-[68px] lg:flex lg:max-h-[calc(100dvh-84px)] lg:min-h-80 lg:flex-col`}
        >
          <nav aria-label={t('core.reviews.panel')} className="flex border-b border-[var(--border-subtle)] px-2">
            {sides.map(([id, name, count]) => (
              <button
                key={id}
                type="button"
                aria-current={side === id ? 'page' : undefined}
                onClick={() => setSide(id)}
                className={`inline-flex min-h-11 items-center gap-1.5 border-b-2 px-2.5 text-sm ${FOCUS} ${side === id ? 'border-[var(--accent-solid)] font-medium' : `border-transparent ${MUTED}`}`}
              >
                {name}
                {count > 0 && <span className="text-xs tabular-nums">{formatNumber(count)}</span>}
              </button>
            ))}
          </nav>
          <div className="min-h-0 flex-1 lg:overflow-y-auto">
            {side === 'notes' && client && (
              <p className={`border-b border-[var(--border-subtle)] px-4 py-2.5 text-xs ${MUTED}`}>
                {t('core.reviews.team_only')}
              </p>
            )}
            {side === 'client' && client && (
              <ClientSide
                address={address}
                client={client}
                agency={agency}
                timeZone={user.timeZone}
                active={active}
                onPick={pick}
                where={({ place: one, version: from }) => {
                  const at = placeOf(one);

                  return from === review.version ? at : t('core.reviews.on_version', { place: at, version: from });
                }}
              />
            )}
            {side === 'notes' &&
              (version && !version.draft ? (
                <Notes
                  talk={talk}
                  talking={talking}
                  review={review}
                  version={version}
                  active={active}
                  onPick={pick}
                  showDone={showDone}
                  onShowDone={setShowDone}
                />
              ) : (
                <p className={`px-4 py-6 text-sm ${MUTED}`}>{t('core.reviews.comments_later')}</p>
              ))}
            {side === 'details' && (
              <div className="space-y-5 p-4">
                {details}
                {out && (
                  <dl className="text-sm">
                    <dt className={`text-xs ${MUTED}`}>{t('core.reviews.out_answers')}</dt>
                    <dd className="mt-0.5 break-words">
                      {out.to.length === 1
                        ? out.to[0]
                        : t(out.needsAll ? 'core.reviews.out_answers_all' : 'core.reviews.out_answers_one', {
                            names: formatList(out.to),
                          })}
                    </dd>
                  </dl>
                )}
              </div>
            )}
            {side === 'past' && <Past review={review} entries={entries} timeZone={user.timeZone} />}
          </div>
          {side === 'notes' && comments && !compares && (
            <Composer
              talk={talk}
              talking={talking}
              version={version.number}
              place={target}
              ready={ready}
              onCancel={drop}
              onSent={drop}
            />
          )}
          <div className="flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] bg-[var(--surface-base)] p-4 max-lg:fixed max-lg:inset-x-0 max-lg:bottom-0 max-lg:z-10 max-lg:max-h-[40vh] max-lg:overflow-y-auto max-lg:py-3 lg:rounded-b-lg">
            {bar}
          </div>
        </aside>
      </div>
      {asks === 'approve' && (
        <ApproveDialog address={address} review={review} open={open} onClose={() => setAsks('')} />
      )}
      {asks === 'change' && (
        <ChangeDialog
          address={address}
          review={review}
          mine={open.filter(({ author }) => author === talk.me).length}
          onClose={() => setAsks('')}
        />
      )}
      {asks === 'reopen' && <ReopenDialog address={address} review={review} onClose={() => setAsks('')} />}
      {asks === 'download' && last && <DownloadDialog version={last} name={title} onClose={() => setAsks('')} />}
      {asks === 'client' && client?.sends && last && (
        <SendDrawer
          address={address}
          title={title}
          client={client}
          version={last}
          open={open}
          agency={agency}
          onClose={() => setAsks('')}
        />
      )}
      {asks === 'register' && client && client.missing.length > 0 && (
        <RegisterDialog address={address} review={review} onClose={() => setAsks('')} />
      )}
      {asks === 'back' && <TakeBackDialog address={address} onClose={() => setAsks('')} />}
      {link && <LinkDialog {...link} onClose={() => setLink(undefined)} />}
      {asks === 'version' && review.tray && (
        <VersionDrawer
          address={address}
          review={review}
          tray={review.tray}
          last={last}
          open={open}
          onClose={() => setAsks('')}
        />
      )}
    </div>
  );
}
