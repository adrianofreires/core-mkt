import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { Button, Notice, formatDate, t } from '../../../web/ui-kit';
import { useIdentityCheck } from '../components/IdentityCheck';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { CARD, LINK, MUTED } from '../records/look';
import { TO_SIGN } from '../records/signing/signing';

/** A document that waits for the person: signings.Mine. */
interface Waiting {
  id: string;
  title: string;
  code: string;
  client: string;
  for: string;
  job?: string;
  until: string;
  phrase: string;
  /** They opened it, and only then they may sign it. */
  read: boolean;
}

interface ToSignProps {
  waiting: Waiting[];
  max: number;
}

/** What waits for the signature of the person for the agency (EM-111). */
export default function ToSign({ waiting, max }: ToSignProps) {
  const { errors, status, user } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { attempt, dialog } = useIdentityCheck();
  const [agrees, setAgrees] = useState(false);
  const [busy, setBusy] = useState(false);
  const read = waiting.filter((one) => one.read).slice(0, max);
  const wrong = errors.agrees || errors.signings || errors.signing || errors.form;
  const sign = () =>
    attempt((onError) =>
      router.post(
        TO_SIGN,
        { signings: read.map(({ id }) => id), agrees },
        {
          preserveScroll: true,
          onError,
          onSuccess: () => setAgrees(false),
          onStart: () => setBusy(true),
          onFinish: () => setBusy(false),
        },
      ),
    );

  return (
    <AgencyLayout title={t('core.sign.mine')} subtitle={t('core.sign.mine_about')}>
      <div className="max-w-4xl space-y-4 text-start">
        {status && <Notice tone="positive">{status}</Notice>}
        {wrong && <Notice tone="danger">{wrong}</Notice>}
        {waiting.length === 0 ? (
          <p className={`text-sm ${MUTED}`}>{t('core.sign.mine_none')}</p>
        ) : (
          <>
            <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
              {waiting.map((one) => (
                <li key={one.id} className="flex flex-wrap items-center justify-between gap-3 px-5 py-4 text-sm">
                  <div className="min-w-0 space-y-0.5 break-words">
                    <p className="font-medium">{one.title}</p>
                    <p className={`text-xs ${MUTED}`}>
                      <bdi>{one.client}</bdi> · <bdi className="font-mono">{one.code}</bdi>
                    </p>
                    <p className={`text-xs tabular-nums ${MUTED}`}>
                      {t('core.sign.mine_until', { date: formatDate(one.until) })}
                    </p>
                  </div>
                  <div className="flex items-center gap-3">
                    {one.read && <span className={`text-xs ${MUTED}`}>{t('core.sign.mine_read')}</span>}
                    <Link
                      href={`${TO_SIGN}/${one.id}`}
                      aria-label={`${t(one.read ? 'core.sign.mine_again' : 'core.sign.mine_first')}: ${one.title}`}
                      className={`inline-flex min-h-10 items-center ${LINK}`}
                    >
                      {t(one.read ? 'core.sign.mine_again' : 'core.sign.mine_first')}
                    </Link>
                  </div>
                </li>
              ))}
            </ul>
            {read.length > 0 && (
              <section className={`${CARD} space-y-4 p-5 text-sm`}>
                {user.hasSecondFactor ? (
                  <>
                    <label className="flex items-start gap-3">
                      <input
                        type="checkbox"
                        checked={agrees}
                        onChange={(event) => setAgrees(event.target.checked)}
                        className="mt-0.5 size-4 shrink-0 accent-[var(--accent-solid)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
                      />
                      <span className="min-w-0 space-y-1 break-words">
                        {[...new Set(read.map(({ phrase }) => phrase))].map((phrase) => (
                          <span key={phrase} className="block">
                            {phrase}
                          </span>
                        ))}
                      </span>
                    </label>
                    <div className="flex flex-wrap items-center gap-3">
                      <Button variant="primary" disabled={!agrees || busy} onClick={sign}>
                        {t('core.sign.mine_sign', { count: read.length })}
                      </Button>
                      <span className={`text-xs ${MUTED}`}>
                        {t(read.length === waiting.length ? 'core.sign.mine_all' : 'core.sign.mine_only')}
                      </span>
                    </div>
                  </>
                ) : (
                  <>
                    <p>{t('core.sign.needs_factor')}</p>
                    <Link href="/app/two-factor" className={`inline-flex min-h-10 items-center ${LINK}`}>
                      {t('core.sign.factor_set')}
                    </Link>
                  </>
                )}
              </section>
            )}
          </>
        )}
      </div>
      {dialog}
    </AgencyLayout>
  );
}
