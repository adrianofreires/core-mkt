import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  AgencyMark,
  Button,
  Dialog,
  IconArrow,
  IconCheck,
  IconMessage,
  IconUndo,
  Menu,
  Notice,
  TextAreaField,
  formatChoice,
  formatDate,
  formatDateTime,
  formatList,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { useFresh, useHold } from '../records/fresh';
import { IconName } from '../records/IconName';
import { CARD, H2, MUTED, PRIMARY_LINK } from '../records/look';
import { RecordCell } from '../records/RecordCell';
import { Compare } from '../records/reviews/Compare';
import { Reasons, Wrong } from '../records/reviews/dialogs';
import { FOCUS, FileAddress } from '../records/reviews/Picture';
import type { Place, Version } from '../records/reviews/review';
import { Stage, isNarrow } from '../records/reviews/Stage';
import { Strip } from '../records/reviews/Strip';
import type { CustomValue } from '../records/types';
import type { Sheet, TheirAnswer } from './approvals';
import { TheirNotes, WriteNote } from './TheirNotes';
import { BACK, type Works } from './works';

export interface ApprovalProps {
  kind: Works;
  sheet: Sheet;
  custom: CustomValue[];
}

/** What the pages of a contact share, in the portal and by a link. */
interface Around {
  agency: { name: string; logo: string };
  user: { name?: string; timeZone: string };
  portal?: { preview: boolean };
  errors: Record<string, string>;
  [key: string]: unknown;
}

const KEEP = { preserveScroll: true, preserveState: true };

/** The kind of the files of a version, for a sentence about them. */
function whatOf({ items, caption }: Version): string {
  const kinds = new Set(items.map(({ kind }) => (kind === 'link' ? 'video' : kind)));

  return t('core.reviews.theirs_what', {
    count: items.length,
    kind: kinds.size === 1 ? [...kinds][0] : 'file',
    caption: String(!!caption && items.length > 0),
  });
}

/** What the agency sent to approve, the comments of the client about it, and their answer (EM-91). */
export function Approval({ kind, sheet, custom, heading }: ApprovalProps & { heading?: ReactNode }) {
  const { agency, user, portal, errors } = usePage<Around>().props;
  const address = `${kind.path}/${sheet.id}`;
  const { versions, answers } = sheet;
  const [seen, setSeen] = useState(sheet.version);
  const [at, setAt] = useState(0);
  const [place, setPlace] = useState<Place>();
  const [ready, setReady] = useState(false);
  const [active, setActive] = useState('');
  const [asks, setAsks] = useState<'' | 'approve' | 'change'>('');
  const [compares, setCompares] = useState(false);
  useHold(!!place);
  useFresh(['sheet', 'custom']);

  const drop = () => {
    setPlace(undefined);
    setReady(false);
  };
  const go = (number: number) => {
    setSeen(number);
    setAt(0);
    drop();
    setCompares(false);
  };
  useEffect(() => go(sheet.version), [sheet.version]);

  const version = versions.find(({ number }) => number === seen) ?? versions.at(-1)!;
  const index = version.items[at] ? at : 0;
  const item = version.items.at(index);
  const acts = sheet.acts && version.number === sheet.version;
  const notes = useMemo(
    () => sheet.notes.filter((one) => one.version === version.number),
    [sheet.notes, version.number],
  );
  const own = notes.filter(({ mine, resolved }) => mine && !resolved).length;
  const here = answers.filter((one) => one.version === version.number);
  const said = here.findLast(({ mine }) => mine);
  const by = sheet.by || t('core.showing.team', { agency: agency.name });
  const files = (id: string, download?: boolean) => `${address}/files/${id}/open${download ? '?download' : ''}`;

  const point = (next: Place | undefined, done: boolean) => {
    setPlace(next);
    setActive('');
    if (!next) return setReady(false);
    // Drawing takes several lines, so the keyboard of a phone waits until somebody touches the field.
    if (!done || (next.marks && isNarrow())) return;
    setReady(true);
    const mark = document.querySelector('[data-new-place]');
    if (mark && isNarrow() && mark.getBoundingClientRect().bottom > window.innerHeight * 0.5)
      mark.scrollIntoView({ block: 'center' });
  };
  const target = place ?? (item && item.kind !== 'image' && version.items.length > 1 ? { slide: index } : undefined);
  const narrow = custom.filter(({ wide }) => !wide);

  let end: ReactNode = null;
  if (acts) {
    end = (
      <div className="grid grid-cols-2 gap-2 border-t border-[var(--border-subtle)] bg-[var(--surface-base)] p-4 max-lg:fixed max-lg:inset-x-0 max-lg:bottom-0 max-lg:z-10 max-lg:py-3 lg:rounded-b-lg">
        <Button variant="primary" className="min-h-11" onClick={() => setAsks('approve')}>
          {t('core.reviews.approve')}
        </Button>
        <Button className="min-h-11" onClick={() => setAsks('change')}>
          {t('core.reviews.ask_change')}
        </Button>
      </div>
    );
  } else if (sheet.state === 'waits' && !said && version.number === sheet.version) {
    end = (
      <p className={`border-t border-[var(--border-subtle)] p-4 text-sm ${MUTED}`}>
        {portal?.preview && sheet.turn
          ? t('core.reviews.theirs_preview', {
              name: user.name?.split(' ')[0] || t('core.portal.preview_someone'),
            })
          : t('core.reviews.theirs_who', { names: formatChoice(sheet.waits) })}
      </p>
    );
  }

  return (
    <FileAddress.Provider value={files}>
      <div className={`space-y-5 text-start ${acts ? 'max-lg:pb-40' : ''}`}>
        <div className="space-y-2">
          {heading}
          <div className={`flex flex-wrap items-center gap-x-5 gap-y-2 text-sm empty:hidden ${MUTED}`}>
            {sheet.about && (
              <IconName icon={sheet.icon}>
                <span>{sheet.about}</span>
              </IconName>
            )}
            {narrow.map(({ name, cell }) => (
              <span key={name} className="inline-flex flex-wrap items-center gap-x-1.5 break-words">
                {name}: <RecordCell cell={cell} statuses={[]} />
              </span>
            ))}
            {sheet.due && <span>{t('core.reviews.answer_by', { date: formatDate(sheet.due) })}</span>}
            {versions.length > 1 && (
              <span className="flex flex-wrap items-center gap-2">
                <Menu
                  label={t('core.reviews.versions')}
                  text={
                    <span className="text-sm text-[var(--text-primary)]">
                      {t('core.reviews.version', { version: version.number })}
                    </span>
                  }
                  choices={[...versions].reverse().map(({ number }) => ({
                    id: `${number}`,
                    label: t('core.reviews.version', { version: number }),
                    checked: number === version.number,
                    onSelect: () => go(number),
                  }))}
                />
                <Button
                  aria-pressed={compares}
                  onClick={() => {
                    drop();
                    setCompares(!compares);
                  }}
                >
                  {t('core.reviews.what_changed')}
                </Button>
              </span>
            )}
          </div>
        </div>
        {errors.conflict && <Notice tone="warning">{errors.conflict}</Notice>}
        {said ? (
          <Done
            answer={said}
            sheet={sheet}
            what={whatOf(version)}
            path={kind.path}
            agency={agency.name}
            zone={user.timeZone}
          />
        ) : (
          here.length > 0 && (
            <div className={`${CARD} space-y-1 p-5 text-sm`}>
              {here.map((one, key) => (
                <p key={key}>{t(`core.reviews.someone_${one.kind}`, { name: one.name })}</p>
              ))}
              {sheet.state === 'changes' && version.number === sheet.version && (
                <p className={MUTED}>{t('core.reviews.next_version')}</p>
              )}
            </div>
          )
        )}
        <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-5 lg:grid-cols-[minmax(0,1fr)_340px]">
          <div className="min-w-0 space-y-4">
            {sheet.message && version.number === sheet.version && (
              <div className="flex gap-3">
                <AgencyMark name={agency.name} image={agency.logo} />
                <div className="min-w-0 text-sm">
                  <p className="font-medium">{by}</p>
                  <p className="mt-0.5 break-words whitespace-pre-line">{sheet.message}</p>
                </div>
              </div>
            )}
            {custom
              .filter(({ wide }) => wide)
              .map(({ name, cell }) => (
                <section key={name} className="max-w-[65ch] text-sm break-words">
                  <h2 className={H2}>{name}</h2>
                  <div className="mt-1">
                    <RecordCell cell={cell} statuses={[]} />
                  </div>
                </section>
              ))}
            {compares ? (
              <Compare
                key={version.number}
                before={versions[Math.max(0, versions.indexOf(version) - 1)]}
                after={versions.indexOf(version) > 0 ? version : versions[1]}
                onClose={() => setCompares(false)}
              />
            ) : (
              <>
                {item && (
                  <section aria-label={moduleText(`${kind.texts}portal_region`)} className="space-y-3">
                    <Stage
                      item={item}
                      at={index}
                      comments={notes
                        .filter((one) => one.place?.slide === index)
                        .map((one) => ({ ...one, place: one.place ?? undefined }))}
                      place={place}
                      onPlace={point}
                      active={active}
                      onPick={setActive}
                      can={acts && item.kind === 'image' && item.state === 'ready'}
                    />
                    <Strip
                      items={version.items}
                      at={index}
                      onPick={(next) => {
                        setAt(next);
                        drop();
                      }}
                      count={(slide) => notes.filter((one) => !one.resolved && one.place?.slide === slide).length}
                    />
                  </section>
                )}
                {version.caption && (
                  <section aria-label={t('core.reviews.caption')} className={`${CARD} space-y-2 p-5 text-sm`}>
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <h2 className={H2}>{t('core.reviews.caption')}</h2>
                      {acts && (
                        <Button variant="ghost" onClick={() => point({ caption: true }, true)}>
                          <IconMessage />
                          {t('core.reviews.comment_caption')}
                        </Button>
                      )}
                    </div>
                    <p dir="auto" className="max-w-prose break-words whitespace-pre-line">
                      {version.caption}
                    </p>
                  </section>
                )}
              </>
            )}
          </div>
          <aside className={`${CARD} lg:sticky lg:top-6`}>
            <h2 className={`px-4 pt-4 pb-2 ${H2}`}>{t('core.reviews.theirs_comments')}</h2>
            {notes.length > 0 ? (
              <TheirNotes
                notes={notes}
                version={version}
                texts={kind.texts}
                agency={agency.name}
                timeZone={user.timeZone}
                active={active}
                onPick={(one) => {
                  setActive(one.id);
                  if (one.place?.slide !== undefined) setAt(one.place.slide);
                }}
                onErase={
                  acts
                    ? (one) =>
                        router.delete(
                          `${address}/notes/${one.id}?${new URLSearchParams({ sending: sheet.sending })}`,
                          KEEP,
                        )
                    : undefined
                }
              />
            ) : (
              <p className={`px-4 pb-4 text-sm ${MUTED}`}>
                {!acts
                  ? t('core.reviews.theirs_no_comments')
                  : t(item?.kind === 'image' ? 'core.reviews.theirs_comment_help' : 'core.reviews.theirs_comment_text')}
              </p>
            )}
            {acts && !compares && (
              <WriteNote
                address={`${address}/notes`}
                sending={sheet.sending}
                place={place}
                target={target}
                ready={ready}
                max={sheet.max}
                onDrop={drop}
              />
            )}
            {end}
          </aside>
        </div>
        {asks === 'approve' && (
          <Approve
            title={moduleText(`${kind.texts}portal_approve`)}
            about={t('core.reviews.theirs_approve_help', {
              what: whatOf(version),
              version: version.number,
              many: String(version.number > 1),
            })}
            own={own}
            address={address}
            sending={sheet.sending}
            onChange={() => setAsks('change')}
            onClose={() => setAsks('')}
          />
        )}
        {asks === 'change' && <Change sheet={sheet} own={own} address={address} onClose={() => setAsks('')} />}
      </div>
    </FileAddress.Provider>
  );
}

/** Sends the answer, which nobody changes from then on. */
function answer(
  address: string,
  body: { sending: string; kind: 'approve' | 'change'; reasons: string[]; message: string },
  then: { wrong: (text: string) => void; close: () => void; end: () => void },
) {
  router.post(`${address}/answer`, body, {
    preserveState: true,
    onSuccess: then.close,
    onError: (errors) => {
      if (errors.conflict) then.close();
      else then.wrong(Object.values(errors)[0] ?? '');
    },
    onFinish: then.end,
  });
}

interface ApproveProps {
  title: string;
  about: string;
  /** How many comments of theirs are open. */
  own: number;
  address: string;
  sending: string;
  onChange: () => void;
  onClose: () => void;
}

function Approve({ title, about, own, address, sending, onChange, onClose }: ApproveProps) {
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  return (
    <Dialog title={title} onClose={onClose}>
      <p className="text-sm">{about}</p>
      {own > 0 && <p className="text-sm">{t('core.reviews.theirs_left', { count: own })}</p>}
      <Wrong text={error} />
      <div className="flex flex-wrap gap-2">
        <Button
          variant="primary"
          className="min-h-11"
          disabled={busy}
          onClick={() => {
            setBusy(true);
            answer(
              address,
              { sending, kind: 'approve', reasons: [], message: '' },
              { wrong: setError, close: onClose, end: () => setBusy(false) },
            );
          }}
        >
          {t('core.reviews.approve')}
        </Button>
        {own > 0 && (
          <Button className="min-h-11" onClick={onChange}>
            {t('core.reviews.ask_change')}
          </Button>
        )}
        <Button variant="ghost" className="min-h-11" onClick={onClose}>
          {t('core.records.go_back')}
        </Button>
      </div>
    </Dialog>
  );
}

function Change({ sheet, own, address, onClose }: { sheet: Sheet; own: number; address: string; onClose: () => void }) {
  const [picked, setPicked] = useState<string[]>([]);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  return (
    <Dialog title={t('core.reviews.ask_change')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (sheet.reasons.length > 0 && picked.length === 0) return setError(t('core.reviews.no_reason'));
          if (own === 0 && !text.trim()) return setError(t('core.reviews.theirs_say_what'));
          setBusy(true);
          answer(
            address,
            { sending: sheet.sending, kind: 'change', reasons: picked, message: text },
            { wrong: setError, close: onClose, end: () => setBusy(false) },
          );
        }}
      >
        <p className={`text-sm ${MUTED}`}>{t('core.reviews.theirs_change_help')}</p>
        {sheet.reasons.length > 0 && (
          <fieldset>
            <legend className="mb-2 text-sm font-medium">{t('core.reviews.theirs_why')}</legend>
            <Reasons
              all={sheet.reasons}
              picked={picked}
              onPick={(next) => {
                setPicked(next);
                setError('');
              }}
            />
          </fieldset>
        )}
        <TextAreaField
          label={t(own > 0 ? 'core.reviews.theirs_more' : 'core.reviews.theirs_explain')}
          rows={3}
          maxLength={sheet.max}
          value={text}
          hint={own > 0 ? t('core.reviews.theirs_notes_go', { count: own }) : undefined}
          onChange={(event) => {
            setText(event.target.value);
            setError('');
          }}
        />
        <Wrong text={error} />
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" type="submit" className="min-h-11" disabled={busy}>
            {t('core.reviews.ask_change')}
          </Button>
          <Button variant="ghost" className="min-h-11" onClick={onClose}>
            {t('core.records.go_back')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

interface DoneProps {
  answer: TheirAnswer;
  sheet: Sheet;
  what: string;
  path: string;
  agency: string;
  zone: string;
}

/** The answer of whoever looks, with the record that proves it. */
function Done({ answer: one, sheet, what, path, agency, zone }: DoneProps) {
  const now = one.version === sheet.version;
  const Icon = one.kind === 'change' ? IconUndo : IconCheck;
  const facts: [string, string, boolean?][] = [
    [t('core.reviews.receipt_who'), t(`core.reviews.receipt_${one.via}`, { name: one.name, agency })],
    [t('core.reviews.receipt_when'), formatDateTime(one.at, zone)],
    [t('core.reviews.receipt_what'), t('core.reviews.receipt_version', { version: one.version, what })],
    [t('core.reviews.receipt_mark'), one.fingerprint ?? '', true],
  ];

  return (
    <section aria-labelledby="my-answer" className={`${CARD} space-y-3 p-5`}>
      <div className="flex items-start gap-3">
        <Icon className="mt-0.5 size-5 shrink-0" />
        <div className="min-w-0 space-y-1 text-sm">
          <h2 id="my-answer" className={H2}>
            {t(`core.reviews.you_did_${one.kind}`)}
          </h2>
          {now && (
            <p>
              {one.kind === 'change' || sheet.state === 'changes'
                ? t('core.reviews.agency_knows')
                : sheet.waits.length > 0
                  ? t('core.reviews.still_missing', { names: formatList(sheet.waits) })
                  : t('core.reviews.agency_goes')}
            </p>
          )}
          {one.reasons.length > 0 && <p className={MUTED}>{formatList(one.reasons)}</p>}
          {one.message && <p className={`break-words whitespace-pre-line ${MUTED}`}>{one.message}</p>}
        </div>
      </div>
      <details className="text-sm">
        <summary className={`w-fit cursor-pointer rounded py-1 ${MUTED} ${FOCUS}`}>{t('core.reviews.receipt')}</summary>
        <dl className="mt-2 grid gap-x-6 gap-y-2 rounded-md bg-[var(--surface-subtle)] p-4 text-xs sm:grid-cols-2">
          {facts.map(([name, value, mono]) => (
            <div key={name}>
              <dt className={MUTED}>{name}</dt>
              <dd dir={mono ? 'ltr' : undefined} className={`mt-0.5 ${mono ? 'font-mono break-all' : 'break-words'}`}>
                {value}
              </dd>
            </div>
          ))}
        </dl>
        <p className="mt-2 text-xs">{t('core.reviews.receipt_help')}</p>
      </details>
      {sheet.next && (
        <Link
          href={`${path}/${sheet.next.id}`}
          className={`inline-flex min-h-11 max-w-full items-center gap-1.5 ${PRIMARY_LINK} ${FOCUS}`}
        >
          {t('core.reviews.see_next', { title: sheet.next.name })}
          <IconArrow className="size-4 shrink-0 rtl:rotate-180" />
        </Link>
      )}
    </section>
  );
}

export const Back = ({ kind }: { kind: Works }) => (
  <Link href={kind.path} className={BACK}>
    {moduleText(`${kind.texts}portal_back`)}
  </Link>
);
