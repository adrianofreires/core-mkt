import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, Notice, SelectField, TextField, formatDate, formatMoney, t } from '../../../../web/ui-kit';
import { useIdentityCheck } from '../../components/IdentityCheck';
import { MoneyInput } from '../../deal/inputs';
import { FormDrawer } from '../FormDrawer';
import { H2, MUTED } from '../look';
import type { PayDesk, Payment } from './pay';

/** What the client paid by a service such as Asaas, and the way to give it back (EM-150). */
export function Payments({ desk, home }: { desk: PayDesk; home: string }) {
  const [back, setBack] = useState<Payment>();
  const money = (amount: number) => formatMoney(amount, desk.currency);

  return (
    <div className="space-y-3 border-t border-[var(--border-subtle)] pt-3">
      <h3 className={H2}>{t('core.pay.payments')}</h3>
      <ul className="space-y-4">
        {desk.payments!.map((one) => {
          const worth = one.settled || one.gross;
          const there = (amount: number) => formatMoney(amount, one.settledIn || desk.currency);

          return (
            <li key={one.id} className="space-y-1 break-words">
              <p className="flex flex-wrap justify-between gap-x-4">
                <span>
                  {t('core.pay.payment_by', {
                    way: one.way ? t(`core.pay.way_${one.way}`) : t('core.pay.payment_other'),
                    name: one.name,
                    date: formatDate(one.paidOn),
                  })}
                </span>
                <span className="ms-auto font-medium tabular-nums">{money(one.gross)}</span>
              </p>
              {one.settled > 0 && (
                <p className={`text-xs ${MUTED}`}>
                  {t('core.pay.payment_settled', { name: one.name, amount: there(one.settled) })}
                </p>
              )}
              {one.fee > 0 && (
                <p className={`text-xs ${MUTED}`}>{t('core.pay.payment_fee', { amount: there(one.fee) })}</p>
              )}
              <p className={`text-xs ${MUTED}`}>
                {t(one.coming ? 'core.pay.payment_coming' : 'core.pay.payment_arrived', {
                  amount: there(worth - one.fee),
                  date: formatDate(one.day),
                })}
              </p>
              {one.back > 0 && (
                <p className={`text-xs ${MUTED}`}>{t('core.pay.payment_back', { amount: money(one.back) })}</p>
              )}
              {one.disputed && <Notice tone="warning">{t('core.pay.payment_disputed', { name: one.name })}</Notice>}
              {one.asked === 'denied' && (
                <Notice tone="warning">
                  {t('core.pay.back_denied', { name: one.name, amount: money(one.amount) })}
                </Notice>
              )}
              {one.asked === 'asked' && !one.link && (
                <p role="status">{t('core.pay.back_waits', { name: one.name, amount: money(one.amount) })}</p>
              )}
              {one.asked === 'asked' && one.link && (
                <TextField
                  label={t('core.pay.back_waits_link', { amount: money(one.amount) })}
                  dir="ltr"
                  readOnly
                  value={one.link}
                  onChange={() => undefined}
                />
              )}
              {desk.refunds && !one.gone && !one.disputed && one.asked !== 'asked' && one.back < one.gross && (
                <Button variant="ghost" onClick={() => setBack(one)}>
                  {t('core.pay.back_ask', { name: one.name })}
                </Button>
              )}
            </li>
          );
        })}
      </ul>
      {back && (
        <BackDrawer
          payment={back}
          currency={desk.currency}
          path={`${home}/${back.id}/refund`}
          onClose={() => setBack(undefined)}
        />
      )}
    </div>
  );
}

interface BackDrawerProps {
  payment: Payment;
  currency: string;
  path: string;
  onClose: () => void;
}

function BackDrawer({ payment, currency, path, onClose }: BackDrawerProps) {
  const [how, setHow] = useState('all');
  const [amount, setAmount] = useState(0);
  const [reason, setReason] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const { attempt, dialog } = useIdentityCheck();
  const money = (value: number) => formatMoney(value, currency);
  const part = how === 'part';

  return (
    <>
      <FormDrawer
        title={t('core.pay.back_ask', { name: payment.name })}
        submitLabel={t('core.pay.back_run')}
        processing={busy}
        blocked={!reason.trim() || (part && !(amount > 0))}
        dirty={reason !== '' || part}
        onSubmit={() =>
          attempt((onError) =>
            router.post(
              path,
              { amount: part ? amount : 0, reason: reason.trim() },
              {
                preserveScroll: true,
                preserveState: true,
                onStart: () => setBusy(true),
                onFinish: () => setBusy(false),
                onSuccess: onClose,
                onError: (wrong) => {
                  setErrors(wrong);
                  onError(wrong);
                },
              },
            ),
          )
        }
        onClose={onClose}
      >
        {errors.amount && <Notice tone="danger">{errors.amount}</Notice>}
        {payment.whole ? (
          <p className="text-sm">{t('core.pay.back_all', { amount: money(payment.gross - payment.back) })}</p>
        ) : (
          <SelectField label={t('core.pay.back_how')} value={how} onChange={(event) => setHow(event.target.value)}>
            <option value="all">{t('core.pay.back_all', { amount: money(payment.gross - payment.back) })}</option>
            <option value="part">{t('core.pay.back_part')}</option>
          </SelectField>
        )}
        {part && (
          <MoneyInput
            label={`${t('core.pay.back_amount')} (${currency})`}
            currency={currency}
            value={amount}
            onChange={setAmount}
          />
        )}
        <TextField
          label={t('core.pay.back_reason')}
          hint={t('core.pay.back_reason_help')}
          maxLength={300}
          value={reason}
          error={errors.reason}
          onChange={(event) => setReason(event.target.value)}
        />
        <Notice tone="warning">
          {t(payment.coming ? 'core.pay.back_coming' : 'core.pay.back_sure')}{' '}
          {payment.fee > 0 &&
            !payment.coming &&
            t('core.pay.back_fee', { amount: formatMoney(payment.fee, payment.settledIn || currency) })}{' '}
          {payment.way === 'boleto' && t('core.pay.back_boleto', { name: payment.name })}
        </Notice>
      </FormDrawer>
      {dialog}
    </>
  );
}
