import { useEffect, useState, type ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  Drawer,
  IconButton,
  IconCopy,
  IconLock,
  IconMore,
  Menu,
  Notice,
  formatList,
  formatNumber,
  t,
} from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import type { useIdentityCheck } from '../components/IdentityCheck';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, H2, LINK, MUTED, PRIMARY_LINK } from '../records/look';
import { RecordCell } from '../records/RecordCell';
import { Seen } from '../records/showing/Seen';
import { AccessDrawer } from './AccessDrawer';
import { AccessLines } from './AccessLines';
import { AskDrawer, ShowDialog, Unready, Waiting, askedOf, type Asking } from './Asking';
import {
  Refused,
  copyWhenReady,
  passwordDay,
  reveal,
  type Access,
  type EditingAccess,
  type Line,
  type Revealed,
} from './vault';
import { ANCHOR } from './parts';
import { preview } from './PortalAccess';

/** How long a password stays in sight, in seconds. */
const SHOWN = 30;
const SMALL =
  'inline-flex min-h-8 items-center rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-2.5 text-[13px] hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)] max-lg:min-h-10';

interface AccessesProps {
  accesses: Access[];
  /** The form that is open, by its own address. */
  editing?: EditingAccess;
  path: string;
  /** The person may save and delete them, and read who saw each one. */
  keeps: boolean;
  /** Missing for whoever may not ask the client, and while the portal is closed. */
  asking?: Asking | null;
  /** The ID of the client. */
  client: string;
  /** Of the page, which outlives the drawers. */
  attempt: ReturnType<typeof useIdentityCheck>['attempt'];
}

interface Said {
  tone: 'positive' | 'danger';
  text: string;
}

/** How the agency enters the accounts of a client. */
export function Accesses({ accesses, editing, path, keeps, asking, client, attempt }: AccessesProps) {
  const here = `${path}/accesses`;
  const [open, setOpen] = useState<{ id: string; secrets: Revealed }>();
  const [said, setSaid] = useState<Said>();
  const [past, setPast] = useState<Access>();
  const [leaving, setLeaving] = useState<Access>();
  const [showing, setShowing] = useState<Access>();
  const [requesting, setRequesting] = useState<{ access?: Access }>();
  const waiting = accesses.filter(({ state }) => state === 'waiting');
  const rest = accesses.filter(({ state }) => state !== 'waiting');
  const nobody = !asking?.contacts.some(({ sees }) => sees);
  const go = (address: string) => router.visit(address, { preserveState: true, preserveScroll: true });
  const create = (look: string) => (
    <Link href={`${here}/new`} preserveState preserveScroll className={look}>
      {t('core.access.create')}
    </Link>
  );

  /** Runs what needs a password, which may first ask who the person is. */
  const ask = (work: () => Promise<void>) => {
    setSaid(undefined);
    attempt((onError) => {
      work().catch((error: unknown) => {
        const errors = error instanceof Refused ? error.errors : {};
        if (errors.identity) onError(errors);
        else setSaid({ tone: 'danger', text: typeof errors.form === 'string' ? errors.form : t('core.access.failed') });
      });
    });
  };
  const show = ({ id }: Access) => ask(async () => setOpen({ id, secrets: await reveal(`${here}/${id}`, false) }));
  const copy = ({ id, name }: Access) =>
    ask(async () => {
      const copied = await copyWhenReady(reveal(`${here}/${id}`, true).then(({ password }) => password));
      setSaid(
        copied
          ? { tone: 'positive', text: t('core.access.copied', { name }) }
          : { tone: 'danger', text: t('core.access.copy_failed') },
      );
    });
  const copyPlain = (text: string, done: string) =>
    copyWhenReady(Promise.resolve(text)).then((copied) =>
      setSaid(copied ? { tone: 'positive', text: done } : { tone: 'danger', text: t('core.access.copy_failed') }),
    );

  /** What changes in the portal. The page says how it went, unless the server refused. */
  const change = (method: 'post' | 'delete', address: string) => {
    setSaid(undefined);
    router.visit(`${here}/${address}`, {
      method,
      preserveScroll: true,
      preserveState: true,
      onError: ({ form }) => form && setSaid({ tone: 'danger', text: form }),
    });
  };

  /** Asking, and what the client sees. */
  const outward = (access: Access) => {
    if (!asking) return [];
    const { id, way, state, ask: asked, inPortal } = access;
    const erased = state === 'erased';

    return [
      ...(asked
        ? [
            {
              id: 'again',
              label: t('core.access.ask_again'),
              onSelect: () => change('post', `${id}/ask/again`),
            },
            { id: 'cancel', label: t('core.access.ask_cancel'), onSelect: () => change('delete', `${id}/ask`) },
          ]
        : (erased || way === 'password') && !nobody
          ? [
              {
                id: 'ask',
                label: t(erased ? 'core.access.ask_send' : 'core.access.ask_change'),
                onSelect: () => setRequesting({ access }),
              },
            ]
          : []),
      ...(erased
        ? []
        : [
            {
              id: 'portal',
              label: t(inPortal ? 'core.access.hide_portal' : 'core.access.show'),
              onSelect: () => (inPortal ? change('delete', `${id}/portal`) : setShowing(access)),
            },
          ]),
    ];
  };

  return (
    <>
      {said && <Notice tone={said.tone}>{said.text}</Notice>}
      {waiting.length > 0 && (
        <Waiting
          list={waiting}
          onAgain={asking ? ({ id }) => change('post', `${id}/ask/again`) : undefined}
          onCancel={asking ? ({ id }) => change('delete', `${id}/ask`) : undefined}
        />
      )}
      <section aria-labelledby="accesses" className={CARD}>
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border-subtle)] py-3 ps-5 pe-3">
          <div className="min-w-0">
            <h2 id="accesses" className={H2}>
              {t('core.access.tab')}
            </h2>
            <p className={`text-[13px] ${MUTED}`}>{t('core.access.help')}</p>
          </div>
          {keeps && (rest.length > 0 || asking) && (
            <div className="flex flex-wrap items-center gap-2">
              {asking && !nobody && <Button onClick={() => setRequesting({})}>{t('core.access.ask_client')}</Button>}
              {rest.length > 0 && create(LINK)}
            </div>
          )}
        </div>
        {asking && nobody && (
          <p className={`border-b border-[var(--border-subtle)] px-5 py-3 text-start text-[13px] ${MUTED}`}>
            {t('core.access.ask_needs_area')}{' '}
            <Link href={`${path}/contacts`} className={ANCHOR}>
              {t('core.access.ask_contacts')}
            </Link>
          </p>
        )}
        {rest.length === 0 ? (
          <div className="space-y-4 px-5 py-10 text-center">
            <p className="text-sm font-medium">{t('core.access.none')}</p>
            <p className={`mx-auto max-w-[48ch] text-sm ${MUTED}`}>
              {keeps ? t('core.access.none_help') : t('core.access.none_seen')}
            </p>
            {keeps && <p>{create(PRIMARY_LINK)}</p>}
          </div>
        ) : (
          <ul className="divide-y divide-[var(--border-subtle)]">
            {rest.map((access) => (
              <Row
                key={access.id}
                access={access}
                secrets={open?.id === access.id ? open.secrets : undefined}
                onShow={() => show(access)}
                onHide={() => setOpen(undefined)}
                onCopy={() => copy(access)}
                onCopyPlain={copyPlain}
                menu={
                  keeps && (
                    <Menu
                      label={t('core.access.options', { name: access.name })}
                      icon={<IconMore />}
                      choices={[
                        {
                          id: 'edit',
                          label: t('core.clients.edit_action'),
                          onSelect: () => go(`${here}/${access.id}`),
                        },
                        ...outward(access),
                        { id: 'log', label: t('core.access.see_log'), onSelect: () => setPast(access) },
                        { id: 'delete', label: t('core.access.delete'), onSelect: () => setLeaving(access) },
                      ]}
                    />
                  )
                }
              />
            ))}
          </ul>
        )}
      </section>
      {asking?.previews && !nobody && (
        <p className="text-start text-sm">
          <button type="button" className={ANCHOR} onClick={() => preview(client, '', '/portal/accesses')}>
            {t('core.portal.preview')}
          </button>
        </p>
      )}
      {editing && keeps && (
        <AccessDrawer
          key={editing.access?.id ?? 'new'}
          editing={editing}
          path={here}
          attempt={attempt}
          onSaved={() => setOpen(undefined)}
          onClose={() => go(here)}
        />
      )}
      {past && <Log access={past} path={here} onClose={() => setPast(undefined)} />}
      {requesting && asking && (
        <AskDrawer
          key={requesting.access?.id ?? 'new'}
          access={requesting.access}
          asking={asking}
          path={here}
          onClose={() => setRequesting(undefined)}
        />
      )}
      {showing && (
        <ShowDialog
          access={showing}
          onShow={() => change('post', `${showing.id}/portal`)}
          onClose={() => setShowing(undefined)}
        />
      )}
      {leaving && (
        <ConfirmDialog
          title={t('core.access.delete_question', { name: leaving.name })}
          confirmLabel={t('core.access.delete')}
          onConfirm={() =>
            attempt((onError) => router.delete(`${here}/${leaving.id}`, { preserveScroll: true, onError }))
          }
          onClose={() => setLeaving(undefined)}
        >
          <p className="text-sm">
            {leaving.way === 'password' ? t('core.access.delete_password') : t('core.access.delete_invitation')}
          </p>
          <p className={`text-sm ${MUTED}`}>{t('core.access.delete_record')}</p>
        </ConfirmDialog>
      )}
    </>
  );
}

interface RowProps {
  access: Access;
  /** While they are in sight. */
  secrets?: Revealed;
  onShow: () => void;
  onHide: () => void;
  onCopy: () => void;
  onCopyPlain: (text: string, done: string) => void;
  menu: ReactNode;
}

function Row({ access, secrets, onShow, onHide, onCopy, onCopyPlain, menu }: RowProps) {
  const { timeZone } = usePage<SharedProps>().props.user;
  const { name, people, exposed, since } = access;
  const seen = people.map((person) => person.name);

  return (
    <li className="space-y-3 py-4 ps-5 pe-3">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <h3 className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm font-medium break-words">
            <bdi className="min-w-0">{name}</bdi>
            {access.inPortal && access.state === 'kept' && <Seen />}
          </h3>
          <p className={`flex flex-wrap items-center gap-x-1.5 text-[13px] ${MUTED}`}>
            <span>{t(`core.access.kind_${access.kind}`)}</span>
            {access.url && (
              <>
                <span aria-hidden="true">·</span>
                <a
                  href={access.url}
                  target="_blank"
                  rel="noreferrer noopener"
                  dir="ltr"
                  className={`${ANCHOR} break-all`}
                >
                  {access.url.replace(/^https?:\/\/(www\.)?/, '').replace(/\/$/, '')}
                </a>
              </>
            )}
            {access.onlySome && (
              <>
                <span aria-hidden="true">·</span>
                <span className="inline-flex items-center gap-1">
                  <IconLock className="size-3.5 shrink-0" />
                  {seen.length ? t('core.access.only', { names: formatList(seen) }) : t('core.access.only_owners')}
                </span>
              </>
            )}
          </p>
        </div>
        {menu}
      </div>
      {exposed.length > 0 && (
        <Notice tone="warning">
          {t('core.access.exposed', { names: formatList(exposed), count: exposed.length })}
        </Notice>
      )}
      {access.ask && (
        <div>
          <p className="text-start text-[13px] tabular-nums">{askedOf(access, timeZone)}</p>
          <Unready access={access} />
        </div>
      )}
      <dl className="space-y-2 text-sm">
        {access.state === 'erased' ? (
          <Fact name={t(access.way === 'password' ? 'core.access.password' : 'core.access.no_password')}>
            {t(access.way === 'password' ? 'core.access.erased_by' : 'core.access.uninvited_by', {
              name: access.theirs?.name || t('core.notices.someone'),
              date: access.theirs ? passwordDay(access.theirs.at, timeZone) : '',
            })}
          </Fact>
        ) : access.way === 'invitation' ? (
          <Fact name={t('core.access.no_password')}>
            {access.holder ? t('core.access.given_to', { holder: access.holder }) : t('core.access.invited')}
          </Fact>
        ) : (
          <>
            {access.host && (
              <Fact name={t('core.access.host')}>
                <span dir="ltr" className="break-all">
                  {access.host}
                </span>
                <IconButton
                  label={t('core.access.copy_host', { name })}
                  onClick={() => onCopyPlain(access.host, t('core.access.copied_host'))}
                >
                  <IconCopy />
                </IconButton>
              </Fact>
            )}
            {access.port > 0 && (
              <Fact name={t('core.access.port')}>
                <span dir="ltr" className="tabular-nums">
                  {access.port}
                </span>
              </Fact>
            )}
            {access.username && (
              <Fact name={t('core.access.username')}>
                <span dir="ltr" className="break-all">
                  {access.username}
                </span>
                <IconButton
                  label={t('core.access.copy_username', { name })}
                  onClick={() => onCopyPlain(access.username, t('core.access.copied_username'))}
                >
                  <IconCopy />
                </IconButton>
              </Fact>
            )}
            <Fact name={t('core.access.password')}>
              {secrets ? (
                <span dir="ltr" className="font-mono break-all">
                  {secrets.password}
                </span>
              ) : (
                <span className="font-mono tracking-widest" role="img" aria-label={t('core.access.hidden')}>
                  ••••••••••
                </span>
              )}
              <span className="flex flex-wrap gap-2">
                {secrets ? (
                  <button type="button" className={SMALL} onClick={onHide}>
                    {t('core.access.hide')}
                    <Countdown key={access.id} onOver={onHide} />
                  </button>
                ) : (
                  <button
                    type="button"
                    className={SMALL}
                    aria-label={t('core.access.see_of', { name })}
                    onClick={onShow}
                  >
                    {t('core.access.see')}
                  </button>
                )}
                <button
                  type="button"
                  className={SMALL}
                  aria-label={t('core.access.copy_of', { name })}
                  onClick={onCopy}
                >
                  {t('core.access.copy')}
                </button>
              </span>
            </Fact>
            {secrets?.fields.map((field) => (
              <Fact key={field.name} name={field.name}>
                <span dir="ltr" className="font-mono break-all whitespace-pre-line">
                  {field.value}
                </span>
              </Fact>
            ))}
            {access.secondFactor && <Fact name={t('core.access.second_factor')}>{access.secondFactor}</Fact>}
            {access.kept.includes('note') && (
              <Fact name={t('core.access.note')}>
                {secrets ? (
                  <span className="whitespace-pre-line">{secrets.note}</span>
                ) : (
                  <span className={MUTED}>{t('core.access.with_password')}</span>
                )}
              </Fact>
            )}
            {since && (
              <Fact name={t('core.access.since')}>
                <span className="tabular-nums">
                  {access.theirs
                    ? t('core.access.since_sent', {
                        date: passwordDay(since, timeZone),
                        name: access.theirs.name || t('core.notices.someone'),
                      })
                    : passwordDay(since, timeZone)}
                </span>
              </Fact>
            )}
          </>
        )}
        {access.custom.map((field) => (
          <Fact key={field.name} name={field.name}>
            <RecordCell cell={field.cell} statuses={[]} />
          </Fact>
        ))}
      </dl>
    </li>
  );
}

function Fact({ name, children }: { name: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
      <dt className={`w-full break-words sm:w-36 ${MUTED}`}>{name}</dt>
      <dd className="flex min-w-0 flex-1 flex-wrap items-center gap-2 break-words">{children}</dd>
    </div>
  );
}

/** The seconds left until a password leaves the screen. */
function Countdown({ onOver }: { onOver: () => void }) {
  const [left, setLeft] = useState(SHOWN);
  useEffect(() => {
    if (left <= 0) {
      onOver();

      return;
    }
    const next = setTimeout(() => setLeft(left - 1), 1000);

    return () => clearTimeout(next);
  }, [left]);

  return (
    <span className={`ms-1.5 tabular-nums ${MUTED}`}>{t('core.access.seconds', { count: formatNumber(left) })}</span>
  );
}

/** Who did what with an access. */
function Log({ access, path, onClose }: { access: Access; path: string; onClose: () => void }) {
  const [log, setLog] = useState<{ lines: Line[]; more: boolean }>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const gone = new AbortController();
    fetch(`${path}/${access.id}/log`, { headers: { Accept: 'application/json' }, signal: gone.signal })
      .then((response) => (response.ok ? response.json() : Promise.reject(new Error(String(response.status)))))
      .then((answer: { lines: Line[]; more: boolean }) => setLog(answer))
      .catch(() => gone.signal.aborted || setFailed(true));

    return () => gone.abort();
  }, [path, access.id]);

  return (
    <Drawer title={t('core.access.log_of', { name: access.name })} onClose={onClose}>
      <p className={`mb-4 text-start text-sm ${MUTED}`}>{t('core.access.log_help')}</p>
      {failed && <Notice tone="danger">{t('core.access.failed')}</Notice>}
      {log && <AccessLines lines={log.lines} />}
      {log?.more && (
        <p className="mt-3 text-start text-sm">
          <Link href="/app/settings/accesses" className={ANCHOR}>
            {t('core.access.log_more')}
          </Link>
        </p>
      )}
    </Drawer>
  );
}
