import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, Dialog, IconCheck, formatDate, formatMoney, t } from '../../../../web/ui-kit';
import { CARD, H2 } from '../look';
import { byWay, type Automatic } from './pay';

interface AutomaticPartProps {
  of: Automatic;
  due: string;
  /** The bank already has the order, so the client cannot pay it in another way meanwhile. */
  scheduled?: boolean;
  /** Where the client turns it off. The team only looks. */
  stop?: string;
}

/** What a client reads of the payments that they allowed, and how to stop them (EM-154). */
export function AutomaticPart({ of, due, scheduled, stop }: AutomaticPartProps) {
  const [asks, setAsks] = useState(false);
  const amount = formatMoney(of.upTo, of.currency);
  const card = of.label;

  return (
    <section className={`${CARD} space-y-3 p-5 text-sm sm:p-6`}>
      <h2 className={`flex items-center gap-2 ${H2}`}>
        <IconCheck className="size-4 shrink-0 text-[var(--status-positive)]" />
        {t('core.pay.auto')}
      </h2>
      {of.what === 'takes' && (
        <p className="font-medium">
          {t(byWay('core.pay.auto_takes', of), { card, date: formatDate(due) })}{' '}
          {t(scheduled ? 'core.pay.auto_scheduled' : 'core.pay.auto_sooner')}
        </p>
      )}
      {of.what === 'more' && <p className="font-medium">{t('core.pay.auto_more', { amount })}</p>}
      {of.what === 'refused' && <p className="font-medium">{t(byWay('core.pay.auto_refused', of), { card })}</p>}
      {of.what === 'other' && <p className="font-medium">{t(byWay('core.pay.auto_other', of))}</p>}
      {of.what === 'late' && <p className="font-medium">{t(byWay('core.pay.auto_late', of))}</p>}
      <p>{t(byWay('core.pay.auto_for', of), { card, amount })}</p>
      {stop && (
        <Button variant="ghost" onClick={() => setAsks(true)}>
          {t('core.pay.auto_cancel')}
        </Button>
      )}
      {stop && asks && (
        <Dialog title={t('core.pay.auto_cancel_ask')} onClose={() => setAsks(false)}>
          <p className="text-sm">{t(byWay('core.pay.auto_cancel_help', of), { card })}</p>
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="ghost" onClick={() => setAsks(false)}>
              {t('core.pay.auto_keep_on')}
            </Button>
            <Button
              variant="danger"
              onClick={() => router.post(stop, {}, { preserveScroll: true, onFinish: () => setAsks(false) })}
            >
              {t('core.pay.auto_cancel')}
            </Button>
          </div>
        </Dialog>
      )}
    </section>
  );
}
