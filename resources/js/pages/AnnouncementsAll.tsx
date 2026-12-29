import { useEffect, useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, Drawer, IconMore, Menu, Notice, formatDateTime, t } from '../../../web/ui-kit';
import { NewLink, Tabs } from '../announcements/Tabs';
import { Write, type Writing } from '../announcements/Write';
import { whom, when, type Choices, type Row, type State } from '../announcements/manage';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { useFresh } from '../records/fresh';
import { CARD, H2, MUTED } from '../records/look';
import { useSaid } from '../records/Offered';
import { RecordCell } from '../records/RecordCell';

const PATH = '/app/announcements';
const STATES: State[] = ['on', 'next', 'draft', 'over'];
const STAY = { preserveScroll: true };

interface AnnouncementsAllProps {
  all: Row[];
  /** There are older ones, which the page leaves out. */
  more: boolean;
  choices: Choices;
  writing: Writing | null;
  maxTitle: number;
}

/** Every announcement of the agency, for whoever takes care of them. */
export default function AnnouncementsAll({ all, more, choices, writing, maxTitle }: AnnouncementsAllProps) {
  const { url, props } = usePage<SharedProps & { errors: Record<string, string> }>();
  const { notice, bar } = useSaid();
  const [seeing, setSeeing] = useState<Row>();
  const [erasing, setErasing] = useState<Row>();
  useFresh(['all'], 'core');

  return (
    <AgencyLayout title={t('core.announcements.title')} actions={<NewLink />}>
      <div className="max-w-3xl space-y-6">
        <Tabs current="all" />
        {notice}
        {!writing && props.errors.form && <Notice tone="danger">{props.errors.form}</Notice>}
        {all.length === 0 && <p className={`${CARD} p-5 text-sm ${MUTED}`}>{t('core.announcements.none')}</p>}
        {STATES.map((state) => {
          const list = all.filter((one) => one.state === state);
          if (state === 'next') list.reverse();

          return (
            list.length > 0 && (
              <section key={state} className="space-y-2 text-start">
                <h2 className={H2}>{t(`core.announcements.state_${state}`)}</h2>
                <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
                  {list.map((one) => (
                    <Line key={one.id} one={one} choices={choices} onSee={setSeeing} onErase={setErasing} />
                  ))}
                </ul>
                {state === 'over' && more && <p className={`text-xs ${MUTED}`}>{t('core.announcements.older')}</p>}
              </section>
            )
          );
        })}
        {bar}
      </div>
      {writing && (
        <Write
          key={url}
          writing={writing}
          choices={choices}
          agency={props.agency.name}
          maxTitle={maxTitle}
          onClose={() => router.visit(`${PATH}/all`, STAY)}
        />
      )}
      {seeing && <Seen one={seeing} timeZone={props.user.timeZone} onClose={() => setSeeing(undefined)} />}
      {erasing && (
        <ConfirmDialog
          title={t('core.announcements.delete_title', { title: erasing.title })}
          confirmLabel={t('core.announcements.delete')}
          onConfirm={() => router.delete(`${PATH}/${erasing.id}`, STAY)}
          onClose={() => setErasing(undefined)}
        >
          <p className="text-start text-sm">{t('core.announcements.delete_help')}</p>
        </ConfirmDialog>
      )}
    </AgencyLayout>
  );
}

interface LineProps {
  one: Row;
  choices: Choices;
  onSee: (one: Row) => void;
  onErase: (one: Row) => void;
}

function Line({ one, choices, onSee, onErase }: LineProps) {
  const { id, title, state } = one;

  return (
    <li className="flex items-start gap-3 py-4 ps-5 pe-3 text-sm">
      <div className="min-w-0 flex-1">
        <h3 className="font-medium break-words">{title}</h3>
        <p className={`mt-0.5 text-[13px] break-words ${MUTED}`}>{whom(one, choices)}</p>
        <p className={`text-[13px] ${MUTED}`}>{when(one)}</p>
        {one.custom.map(({ name, cell }) => (
          <p key={name} className={`text-[13px] break-words ${MUTED}`}>
            {name}: <RecordCell cell={cell} statuses={[]} />
          </p>
        ))}
        {one.clients && choices.toClients === 'off' && state !== 'over' && (
          <p className="mt-1 text-[13px]">{t('core.announcements.not_in_portal')}</p>
        )}
        {one.confirms && (state === 'on' || state === 'over') && (
          <button
            type="button"
            aria-label={t('core.announcements.who_label', { title })}
            onClick={() => onSee(one)}
            className="mt-2 text-[13px] underline underline-offset-4 max-md:min-h-11"
          >
            {t('core.announcements.confirmed_of', { count: one.confirmed, all: one.reached })}
          </button>
        )}
      </div>
      <Menu
        label={t('core.announcements.options', { title })}
        icon={<IconMore />}
        choices={[
          ...(state === 'over'
            ? []
            : [
                {
                  id: 'edit',
                  label: t('core.announcements.change'),
                  onSelect: () => router.visit(`${PATH}/${id}/edit`, STAY),
                },
              ]),
          {
            id: 'copy',
            label: t('core.announcements.duplicate'),
            onSelect: () => router.visit(`${PATH}/new?from=${id}`, STAY),
          },
          ...(state === 'on'
            ? [
                {
                  id: 'end',
                  label: t('core.announcements.end'),
                  onSelect: () => router.post(`${PATH}/${id}/end`, {}, STAY),
                },
              ]
            : []),
          { id: 'delete', label: t('core.announcements.delete'), onSelect: () => onErase(one) },
        ]}
      />
    </li>
  );
}

interface Reader {
  name: string;
  about: string;
  read: string;
}

interface Readers {
  missing: Reader[];
  confirmed: Reader[];
  reminds: boolean;
}

/** Who confirmed one, with who is missing first. */
function Seen({ one, timeZone, onClose }: { one: Row; timeZone: string; onClose: () => void }) {
  const [all, setAll] = useState<Readers>();
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const gone = new AbortController();
    fetch(`${PATH}/${one.id}/readers`, { headers: { Accept: 'application/json' }, signal: gone.signal })
      .then((response) => (response.ok ? response.json() : Promise.reject(new Error(String(response.status)))))
      .then((answer: Readers) => setAll(answer))
      .catch(() => gone.signal.aborted || setFailed(true));

    return () => gone.abort();
  }, [one.id]);
  const part = (title: string, list: Reader[]) =>
    list.length > 0 && (
      <section>
        <h3 className="mb-1 text-sm font-medium">{title}</h3>
        <ul className="divide-y divide-[var(--border-subtle)]">
          {list.map(({ name, about, read }, at) => (
            <li key={at} className="flex flex-wrap justify-between gap-x-4 py-2.5">
              <span className="min-w-0 break-words">
                {name} <span className={MUTED}>· {about}</span>
              </span>
              {read && <span className={`text-[13px] tabular-nums ${MUTED}`}>{formatDateTime(read, timeZone)}</span>}
            </li>
          ))}
        </ul>
      </section>
    );

  return (
    <Drawer
      title={t('core.announcements.who')}
      onClose={onClose}
      footer={
        <>
          {all && all.missing.length > 0 && one.state === 'on' && (
            <Button
              disabled={!all.reminds || busy}
              onClick={() =>
                router.post(
                  `${PATH}/${one.id}/remind`,
                  {},
                  { ...STAY, onStart: () => setBusy(true), onFinish: onClose },
                )
              }
            >
              {t(all.reminds ? 'core.announcements.remind' : 'core.announcements.reminded')}
            </Button>
          )}
          <Button variant="ghost" onClick={onClose}>
            {t('core.records.close')}
          </Button>
        </>
      }
    >
      <div className="space-y-6 text-start text-sm">
        <p className={`break-words ${MUTED}`}>{one.title}</p>
        {failed && <Notice tone="danger">{t('core.access.failed')}</Notice>}
        {all && part(t('core.announcements.missing'), all.missing)}
        {all && part(t('core.announcements.confirmed'), all.confirmed)}
        <p className={`text-xs ${MUTED}`}>{t('core.announcements.no_signature')}</p>
      </div>
    </Drawer>
  );
}
