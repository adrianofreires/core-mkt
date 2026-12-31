import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, IconDownload, Notice, formatDate, formatDateTime, moduleText, t } from '../../../../web/ui-kit';
import { openPath } from '../../files/files';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { CARD, H2, LINK, MUTED } from '../look';
import { SignersDrawer } from '../paper/SignersDrawer';
import { inTurn } from '../queue';
import { AnswerDrawer, MoveDrawer, ProofDrawer, SendDrawer } from './links';
import { People } from './People';
import { TrackCard } from './Track';
import {
  FileDrawer,
  MissingList,
  PrepareDrawer,
  RefuseDrawer,
  ReopenDrawer,
  SignDrawer,
  VoidDrawer,
  untilText,
} from './drawers';
import {
  lacks,
  logText,
  whereAndWhen,
  type Happened,
  type Person,
  type SignedFile,
  type SigningPage,
  type Version,
} from './signing';

interface SigningTabProps {
  /** Of the record. */
  address: string;
  page: SigningPage;
  /** Starts the short way, for what everyone signed before. */
  onAlready?: () => void;
}

type Open =
  | 'prepare'
  | 'signers'
  | 'send'
  | 'sign'
  | 'refuse'
  | 'reopen'
  | 'answer'
  | 'file'
  | { voids: Person }
  | { moves: number }
  | { proves: Person };

const TEXT_LINK =
  'min-h-8 rounded underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]';

/** Closes the text of a record, and says who signed it, who did not, and what happened. */
export function SigningTab({ address, page, onAlready }: SigningTabProps) {
  const { user } = usePage<SharedProps>().props;
  const [open, setOpen] = useState<Open>();
  const [asked, setAsked] = useState('');
  const { now, steps, full, links } = page;
  const ask = links?.ask;
  const home = `${address}/signing`;
  const may = (step: SigningPage['steps'][number]) => steps.includes(step);
  const close = () => setOpen(undefined);
  const drawer = { home, page, onClose: close };
  const goOn = () =>
    inTurn((done) =>
      router.post(
        `${home}/waiting`,
        { seen: page.seen },
        {
          preserveScroll: true,
          preserveState: true,
          onSuccess: () => setAsked(''),
          onError: (wrong) => setAsked(wrong.signing ?? ''),
          onFinish: done,
        },
      ),
    );

  return (
    <div className="space-y-4 text-start">
      {!now && may('prepare') && (
        <section className={`${CARD} space-y-3 p-5`}>
          <h2 className={H2}>{t('core.signing.signers')}</h2>
          {page.people.length > 0 && <People people={page.people} />}
          {page.missing && lacks(page.missing) && (
            <div className="space-y-2 rounded-md bg-[var(--status-warning-soft)] px-3 py-2.5 text-[var(--status-warning)]">
              <MissingList missing={page.missing} />
            </div>
          )}
          <div className="flex flex-wrap gap-2">
            <Button variant="primary" onClick={() => setOpen('prepare')}>
              {t('core.signing.prepare')}
            </Button>
            {page.sides && <Button onClick={() => setOpen('signers')}>{t('core.signing.signers_change')}</Button>}
          </div>
        </section>
      )}
      {!now && !may('prepare') && !may('file') && page.files.length === 0 && (
        <p className={`${CARD} p-5 text-sm ${MUTED}`}>{t('core.signing.draft')}</p>
      )}
      {onAlready && (
        <p className={`text-sm ${MUTED}`}>
          {t('core.signing.already')}{' '}
          <button type="button" className={TEXT_LINK} onClick={onAlready}>
            {t('core.signing.already_run')}
          </button>
        </p>
      )}

      {now?.refusal && (
        <section className={`${CARD} space-y-3 p-5 text-sm`}>
          <h2 className={H2}>{t('core.signing.refused', { name: now.refusal.name ?? '' })}</h2>
          {now.refusal.why && <p className="break-words whitespace-pre-line">{now.refusal.why}</p>}
          {now.count > 0 && <p className={MUTED}>{t('core.signing.refused_stays')}</p>}
          {asked && (
            <p role="alert" className="text-xs text-[var(--status-danger)]">
              {asked}
            </p>
          )}
          {(may('reopen') || may('wait')) && (
            <div className="flex flex-wrap gap-2">
              {may('reopen') && (
                <Button variant="primary" onClick={() => setOpen('reopen')}>
                  {t('core.signing.reopen_change')}
                </Button>
              )}
              {may('wait') && <Button onClick={goOn}>{t('core.signing.wait_again')}</Button>}
            </div>
          )}
        </section>
      )}

      {ask && now && links && (
        <section className={`${CARD} space-y-3 p-5 text-sm`}>
          <h2 className={H2}>{t('core.sign.asked', { name: ask.name ?? '' })}</h2>
          <p className="break-words whitespace-pre-line">{ask.why}</p>
          <p className={`text-xs tabular-nums ${MUTED}`}>
            {t(now.people.length > 1 ? 'core.sign.asked_others' : 'core.sign.asked_alone', {
              at: formatDateTime(ask.at, user.timeZone),
            })}
          </p>
          {now.count > 0 && <p className={MUTED}>{t('core.signing.refused_stays')}</p>}
          <div className="flex flex-wrap gap-2">
            {may('reopen') && now.count === 0 && (
              <Button variant="primary" onClick={() => setOpen('reopen')}>
                {t('core.signing.reopen_change')}
              </Button>
            )}
            {may('answer') && <Button onClick={() => setOpen('answer')}>{t('core.sign.answer')}</Button>}
          </div>
        </section>
      )}

      {now && links && (
        <>
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <h2 className={H2}>
              {page.state === 'complete'
                ? t(now.people.length > 1 ? 'core.signing.finished' : 'core.sign.finished_one')
                : now.people.length > 1
                  ? t('core.signing.progress', { count: now.count, people: now.people.length })
                  : t('core.sign.waiting_one')}
            </h2>
            {page.state === 'waiting' && (
              <p className={`text-xs tabular-nums ${links.late ? 'text-[var(--status-warning)]' : MUTED}`}>
                {t(links.late ? 'core.sign.sent_late' : 'core.sign.sent_on', {
                  at: formatDateTime(links.at, user.timeZone),
                  until: formatDate(links.until),
                })}
              </p>
            )}
          </div>
          {page.state === 'waiting' && !links.open && !links.late && !ask && (
            <Notice tone="warning">{t('core.sign.links_stopped')}</Notice>
          )}
          {now.people.map((person, at) => (
            <TrackCard
              key={at}
              home={home}
              page={page}
              links={links}
              person={person}
              at={at}
              onMove={() => setOpen({ moves: at })}
              onProof={() => setOpen({ proves: person })}
              onRegister={() => setOpen('sign')}
              onVoid={may('void') && person.event && !person.proof ? () => setOpen({ voids: person }) : undefined}
            />
          ))}
          {!ask && (may('send') || may('sign') || may('refuse')) && (
            <div className="flex flex-wrap gap-2">
              {may('send') && (
                <Button variant={links.open ? 'ghost' : 'primary'} onClick={() => setOpen('send')}>
                  {t('core.sign.send_again')}
                </Button>
              )}
              {may('sign') && (
                <Button variant="ghost" onClick={() => setOpen('sign')}>
                  {t('core.signing.register')}
                </Button>
              )}
              {may('refuse') && (
                <Button variant="ghost" onClick={() => setOpen('refuse')}>
                  {t('core.signing.refuse')}
                </Button>
              )}
            </div>
          )}
        </>
      )}

      {now && !links && (
        <section className={`${CARD} space-y-2 p-5`}>
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <h2 className={H2}>
              {page.state === 'complete'
                ? t('core.signing.finished')
                : t('core.signing.progress', { count: now.count, people: now.people.length })}
            </h2>
            {page.state === 'waiting' && now.until && (
              <p className={`text-xs tabular-nums ${now.late ? 'text-[var(--status-warning)]' : MUTED}`}>
                {untilText(now)}
              </p>
            )}
          </div>
          <People people={now.people} signs onVoid={may('void') ? (person) => setOpen({ voids: person }) : undefined} />
          {(may('sign') || may('refuse')) && (
            <div className="flex flex-wrap gap-2 pt-1">
              {may('send') && (
                <Button variant="primary" onClick={() => setOpen('send')}>
                  {t('core.sign.send')}
                </Button>
              )}
              {may('sign') && (
                <Button variant={may('send') ? undefined : 'primary'} onClick={() => setOpen('sign')}>
                  {t('core.signing.register')}
                </Button>
              )}
              {may('refuse') && <Button onClick={() => setOpen('refuse')}>{t('core.signing.refuse')}</Button>}
            </div>
          )}
          {now.count > 0 && <p className={`pt-1 text-xs ${MUTED}`}>{t('core.signing.told')}</p>}
        </section>
      )}

      {full && (now || page.files.length > 0 || may('file')) && (
        <Papers home={home} page={page} onSend={may('file') ? () => setOpen('file') : undefined} />
      )}

      {full && now && (
        <section className={`${CARD} space-y-2 p-5`}>
          <h2 className={H2}>{t('core.signing.log')}</h2>
          <Log version={now} />
        </section>
      )}

      {page.old.map((one) => (
        <Old key={one.number} home={home} version={one} />
      ))}

      {page.state === 'waiting' && may('reopen') && (
        <p className={`text-sm ${MUTED}`}>
          {t('core.signing.reopen_ask')}{' '}
          <button type="button" className={TEXT_LINK} onClick={() => setOpen('reopen')}>
            {t('core.signing.reopen')}
          </button>
        </p>
      )}
      {full && now && now.count > 0 && !now.refusal && (
        <p className={`text-xs ${MUTED}`}>{t('core.signing.not_final')}</p>
      )}

      {open === 'prepare' && <PrepareDrawer {...drawer} textAt={`${address}?tab=text`} />}
      {open === 'signers' && page.sides && <SignersDrawer address={address} {...page.sides} onClose={close} />}
      {open === 'sign' && now && <SignDrawer {...drawer} now={now} />}
      {open === 'refuse' && now && <RefuseDrawer {...drawer} now={now} />}
      {open === 'reopen' && now && <ReopenDrawer {...drawer} now={now} />}
      {open === 'file' && <FileDrawer {...drawer} />}
      {open === 'send' && now && page.send && <SendDrawer {...drawer} now={now} send={page.send} />}
      {open === 'answer' && ask && links && <AnswerDrawer {...drawer} name={ask.name ?? ''} at={links.askOf} />}
      {typeof open === 'object' && 'voids' in open && <VoidDrawer {...drawer} person={open.voids} />}
      {typeof open === 'object' && 'moves' in open && now && (
        <MoveDrawer {...drawer} person={now.people[open.moves]} at={open.moves} />
      )}
      {typeof open === 'object' && 'proves' in open && now && (
        <ProofDrawer
          person={open.proves}
          version={now.number}
          document={page.document ? moduleText(page.document) : ''}
          onClose={close}
        />
      )}
    </div>
  );
}

const ROW = 'flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3';

function Download({ href, label }: { href: string; label: string }) {
  return (
    <a href={href} download aria-label={label} className={`inline-flex min-h-10 items-center gap-2 ${LINK}`}>
      <IconDownload className="size-4" />
      {t('core.signing.download')}
    </a>
  );
}

function Papers({ home, page, onSend }: { home: string; page: SigningPage; onSend?: () => void }) {
  const { now, files, keep, state } = page;
  const good = files.filter(({ state }) => state !== 'refused');
  const done = !now || state === 'complete';
  const waits = !!now && now.count === 0;
  // Whoever signed here left nothing to send.
  const byLink = !!now && now.count > 0 && now.people.every(({ on, proof }) => !on || proof);
  const nowhere = !!page.tray && !(page.tray.stored && page.tray.scanned);

  return (
    <section className={`${CARD} p-5 text-sm`}>
      <h2 className={H2}>{t('core.signing.document')}</h2>
      <ul className="divide-y divide-[var(--border-subtle)]">
        {now && (
          <li className={ROW}>
            <div className="min-w-0 flex-1 basis-52">
              <p className="font-medium">{t('core.signing.final', { number: now.number })}</p>
              <p className={`text-xs ${MUTED}`}>
                {t('core.signing.final_about', { name: now.by ?? '', date: formatDate(now.madeOn) })}
              </p>
            </div>
            <Download href={`${home}/${now.number}/pdf`} label={t('core.signing.final', { number: now.number })} />
          </li>
        )}
        {now && (now.copy || (page.links && state === 'waiting')) && (
          <li className={ROW}>
            <div className="min-w-0 flex-1 basis-52">
              <p className="font-medium">{t('core.sign.copy_file')}</p>
              <p className={`text-xs ${MUTED}`}>
                {t(now.copy ? 'core.sign.copy_ready' : 'core.sign.copy_later')}
                {now.copy &&
                  ` ${keep ? t('core.signing.file_kept_years', { years: keep }) : t('core.signing.file_kept')}`}
              </p>
            </div>
            {now.copy && <Download href={`${home}/${now.number}/signed`} label={t('core.sign.copy_file')} />}
          </li>
        )}
        {files.map((file) => (
          <Signed key={file.id} file={file} keep={keep} />
        ))}
        {good.length === 0 && !waits && !byLink && (
          <li className={ROW}>
            <div className="min-w-0 flex-1 basis-52">
              <p className="font-medium">{t('core.signing.file')}</p>
              <p className={`text-xs ${done && !nowhere ? 'text-[var(--status-warning)]' : MUTED}`}>
                {t(
                  nowhere ? 'core.signing.file_no_place' : done ? 'core.signing.file_lacks' : 'core.signing.file_later',
                )}
              </p>
            </div>
            {onSend && !nowhere && <Button onClick={onSend}>{t('core.signing.file_send')}</Button>}
          </li>
        )}
      </ul>
      {good.length > 0 && onSend && (
        <Button variant="ghost" className="-ms-3" onClick={onSend}>
          {t('core.signing.file_send_another')}
        </Button>
      )}
      {now?.sum && (
        <details className="mt-2">
          <summary className="min-h-8 cursor-pointer rounded text-sm focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]">
            {t('core.signing.mark')}
          </summary>
          <p className={`text-xs ${MUTED}`}>{t('core.signing.mark_about')}</p>
          <p dir="ltr" className="mt-1 font-mono text-xs break-all">
            {t('core.signing.mark_is', { sum: now.sum })}
          </p>
        </details>
      )}
    </section>
  );
}

function Signed({ file, keep }: { file: SignedFile; keep: number }) {
  const refused = file.state === 'refused';

  return (
    <li className={ROW}>
      <div className="min-w-0 flex-1 basis-52">
        <p className="font-medium">{t('core.signing.file')}</p>
        <bdi className={`block truncate text-xs ${MUTED}`}>{file.name}</bdi>
        <p className={`text-xs ${refused ? 'text-[var(--status-danger)]' : MUTED}`}>
          {refused
            ? t('core.signing.file_refused')
            : file.state !== 'ready'
              ? t('core.signing.file_checking')
              : keep
                ? t('core.signing.file_kept_years', { years: keep })
                : t('core.signing.file_kept')}
        </p>
      </div>
      {file.state === 'ready' && <Download href={openPath(file.id, true)} label={file.name} />}
    </li>
  );
}

function Log({ version }: { version: Version }) {
  const first = t('core.signing.log_prepared', { by: version.by ?? '', number: version.number });

  return (
    <ul className="divide-y divide-[var(--border-subtle)] text-sm">
      {[...version.log].reverse().map((one, at) => (
        <Line key={version.log.length - at} at={one.at} text={logText(one)} more={one} />
      ))}
      <Line at={version.at} text={first} />
    </ul>
  );
}

function Line({ at, text, more }: { at: string; text: string; more?: Happened }) {
  const { user } = usePage<SharedProps>().props;

  return (
    <li className={ROW}>
      <div className="min-w-0 flex-1 basis-52 break-words">
        <p>{text}</p>
        {more?.kind === 'signed' && <p className={`text-xs tabular-nums ${MUTED}`}>{whereAndWhen(more)}</p>}
        {more?.why && <p className={`text-xs whitespace-pre-line ${MUTED}`}>{more.why}</p>}
      </div>
      <time dateTime={at} className={`text-xs tabular-nums ${MUTED}`}>
        {formatDateTime(at, user.timeZone)}
      </time>
    </li>
  );
}

/** A version that nobody had signed, and that somebody took back. */
function Old({ home, version }: { home: string; version: Version }) {
  const name = t('core.signing.version', { number: version.number });

  return (
    <details className={`${CARD} p-5 text-sm`}>
      <summary className="cursor-pointer rounded focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]">
        <span className={H2}>{name}</span> <span className={MUTED}>{t('core.signing.old_mark')}</span>
      </summary>
      <p className={`mt-2 text-xs ${MUTED}`}>{t('core.signing.old_about')}</p>
      <Log version={version} />
      <Download href={`${home}/${version.number}/pdf`} label={t('core.signing.final', { number: version.number })} />
    </details>
  );
}
