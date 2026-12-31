import { useEffect, useState, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Avatar, Button, Dialog, IconChevronRight, formatDateTime, moduleText, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, MUTED } from '../records/look';
import { resultOf, type Automation, type Person, type Run } from './automations';

function People({ list, count, className = '' }: { list: Person[]; count: string; className?: string }) {
  return (
    <ul className={`space-y-2 text-sm ${className}`}>
      {list.map((person, index) => (
        <li key={index} className="flex items-center gap-2">
          <Avatar name={person.name} team />
          <bdi className="min-w-0 flex-1 break-words">{person.name}</bdi>
          {count && (
            <span className={`text-xs tabular-nums ${MUTED}`}>{moduleText(count, { count: person.count })}</span>
          )}
        </li>
      ))}
    </ul>
  );
}

interface RunsProps {
  automation: Automation;
  runs: Run[];
  /** When the next one is. */
  coming: string;
  action: ReactNode;
  onMore?: () => void;
}

/** What a rule did, the latest first, and who heard of it. */
export function Runs({ automation, runs, coming, action, onMore }: RunsProps) {
  const { agency } = usePage<SharedProps>().props;
  const [open, setOpen] = useState('');

  return (
    <section aria-label={t('core.automations.runs')} className="space-y-2 text-start">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="me-auto min-w-0">
          <h3 className="text-[15px] font-semibold">{t('core.automations.runs')}</h3>
          <p className={`text-xs tabular-nums ${MUTED}`}>{coming}</p>
        </div>
        {action}
      </div>
      {runs.length > 0 ? (
        <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
          {runs.map((run) => {
            const more = run.told.length > 0;
            const shown = open === run.id;
            const about = [
              run.by && t('core.automations.by', { name: run.by }),
              run.already > 0 && t('core.automations.already', { count: run.already }),
            ].filter(Boolean);

            return (
              <li key={run.id} className="text-sm">
                <button
                  type="button"
                  disabled={!more}
                  aria-expanded={more ? shown : undefined}
                  onClick={() => setOpen(shown ? '' : run.id)}
                  className="flex min-h-12 w-full items-center gap-3 px-4 py-2 text-start focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)] enabled:hover:bg-[var(--surface-subtle)]"
                >
                  <span className="w-52 shrink-0 tabular-nums max-md:w-28">
                    {formatDateTime(run.at, agency.timeZone)}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className={run.failed ? 'text-[var(--status-danger)]' : more ? '' : MUTED}>
                      {resultOf(run)}
                    </span>
                    {about.length > 0 && <span className={`block text-xs ${MUTED}`}>{about.join(' · ')}</span>}
                  </span>
                  {more && (
                    <IconChevronRight
                      className={`size-4 shrink-0 ${MUTED} ${shown ? 'rotate-90' : 'rtl:-scale-x-100'}`}
                    />
                  )}
                </button>
                {shown && (
                  <People list={run.told} count={automation.count} className="px-4 pt-2 pb-3 md:ps-[14.75rem]" />
                )}
              </li>
            );
          })}
        </ul>
      ) : (
        <p className={`text-sm ${MUTED}`}>{t('core.automations.none')}</p>
      )}
      {onMore && (
        <Button variant="ghost" onClick={onMore}>
          {t('core.automations.more')}
        </Button>
      )}
      <p className={`text-xs ${MUTED}`}>{t('core.automations.kept')}</p>
    </section>
  );
}

interface Preview {
  people: Person[];
  already: number;
}

/** Says who would hear of what before anything goes out. */
export function RunDialog({
  automation,
  path,
  onClose,
}: {
  automation: Automation;
  path: string;
  onClose: () => void;
}) {
  const [found, setFound] = useState<Preview | 'failed'>();
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const stop = new AbortController();
    fetch(`${path}/preview`, { headers: { Accept: 'application/json' }, signal: stop.signal })
      .then(async (response) => {
        if (!response.ok) throw new Error(`The preview answered ${response.status}`);
        setFound((await response.json()) as Preview);
      })
      .catch((error) => {
        if (stop.signal.aborted) return;
        console.error(error);
        setFound('failed');
      });

    return () => stop.abort();
  }, [path]);

  const close = <Button onClick={onClose}>{t('core.automations.close')}</Button>;
  if (!found || found === 'failed') {
    return (
      <Dialog title={t('core.automations.run')} onClose={onClose}>
        <p role="status" className="text-sm">
          {t(found ? 'core.automations.ask_failed' : 'core.automations.looking')}
        </p>
        <div className="flex justify-end">{close}</div>
      </Dialog>
    );
  }
  const { people, already } = found;
  const failed = automation.last?.failed;
  const send = (label: string) => (
    <Button
      variant="primary"
      disabled={busy}
      onClick={() =>
        router.post(
          `${path}/run`,
          {},
          { preserveScroll: true, onStart: () => setBusy(true), onSuccess: onClose, onFinish: () => setBusy(false) },
        )
      }
    >
      {label}
    </Button>
  );
  const cancel = (
    <Button variant="ghost" disabled={busy} onClick={onClose}>
      {t('core.form.cancel')}
    </Button>
  );
  if (people.length === 0) {
    return (
      <Dialog title={t('core.automations.ask_none')} onClose={onClose}>
        <p className="text-sm">
          {already > 0 ? t('core.automations.ask_done') : moduleText(`${automation.texts}_none`)}
        </p>
        <div className="flex flex-wrap justify-end gap-2">
          {/* The run of the day still has to end well. */}
          {failed ? (
            <>
              {cancel}
              {send(t('core.automations.retry'))}
            </>
          ) : (
            close
          )}
        </div>
      </Dialog>
    );
  }

  return (
    <Dialog title={t('core.automations.ask', { count: people.length })} onClose={onClose}>
      <People list={people} count={automation.count} className="max-h-[50dvh] overflow-y-auto" />
      {automation.kind === 'records' && (
        <p className={`text-xs ${MUTED}`}>
          {[
            t('core.automations.ask_help'),
            already > 0 && t('core.automations.ask_already'),
            !automation.enabled && t('core.automations.ask_off'),
          ]
            .filter(Boolean)
            .join(' ')}
        </p>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        {cancel}
        {send(t('core.automations.send'))}
      </div>
    </Dialog>
  );
}
