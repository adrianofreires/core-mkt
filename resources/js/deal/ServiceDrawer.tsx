import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, Drawer, Notice, SelectField, TextField, t, type Service } from '../../../web/ui-kit';
import { MUTED } from '../records/look';
import { BillField, OthersField } from './DealField';
import { WRONG } from './deal';
import { MoneyInput, PercentInput, ScopeFields } from './inputs';

export const SERVICES = '/app/settings/services';

interface ServiceDrawerProps {
  /** Without it, a new one. */
  service?: Service & { removed: boolean };
  currency: string;
  /** Those with tasks that a service may bring to its project. */
  templates: { value: string; text?: string }[];
  onClose: () => void;
}

/** A service of the catalog. A change is for the next contracts, and never for those that exist. */
export function ServiceDrawer({ service, currency, templates, onClose }: ServiceDrawerProps) {
  const [now, setNow] = useState<Service>(
    () =>
      service ?? {
        id: '',
        name: '',
        includes: '',
        excludes: '',
        term: '',
        needs: '',
        money: 'agency',
        bill: 'month',
        price: 0,
        currency,
        percent: 0,
        base: '',
        template: '',
      },
  );
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const set = (part: Partial<Service>) => {
    setErrors((was) => Object.fromEntries(Object.entries(was).filter(([name]) => !(name in part))));
    setNow((was) => ({ ...was, ...part }));
  };
  const visit = {
    preserveScroll: true,
    onStart: () => setBusy(true),
    onFinish: () => setBusy(false),
    onSuccess: onClose,
    onError: setErrors,
  };
  // The price of a service from before the agency changed its currency.
  const other = !!service?.price && service.currency !== currency;
  const save = () => {
    if (!now.name.trim()) return setErrors({ name: t('core.form.required') });
    if (now.bill === 'share' ? now.percent === WRONG : now.price === WRONG) return;
    const { id: _, currency: _currency, ...fields } = now;
    if (service) router.put(`${SERVICES}/${service.id}`, fields, visit);
    else router.post(SERVICES, fields, visit);
  };

  return (
    <Drawer
      title={service?.name ?? t('core.services.new')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={busy} onClick={save}>
            {t('core.records.save')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          {service && !service.removed && (
            <Button
              variant="ghost"
              className="ms-auto"
              disabled={busy}
              onClick={() => router.delete(`${SERVICES}/${service.id}`, visit)}
            >
              {t('core.services.remove')}
            </Button>
          )}
        </>
      }
    >
      <form
        noValidate
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          save();
        }}
      >
        {errors.form && <Notice tone="danger">{errors.form}</Notice>}
        <TextField
          label={t('core.deal.name')}
          required
          autoComplete="off"
          maxLength={160}
          value={now.name}
          error={errors.name}
          onChange={(event) => set({ name: event.target.value })}
        />
        <div className="grid items-start gap-5 sm:grid-cols-2">
          <BillField value={now.bill} onChange={(bill) => set({ bill })} />
          {now.bill === 'share' ? (
            <PercentInput
              label={t('core.deal.percent_label')}
              value={now.percent}
              error={errors.percent}
              onChange={(percent) => set({ percent })}
            />
          ) : (
            <MoneyInput
              label={t('core.services.price', { currency })}
              hint={other ? t('core.services.other_currency', { currency }) : t('core.services.price_help')}
              currency={currency}
              value={now.price}
              error={errors.price}
              onChange={(price) => set({ price })}
            />
          )}
        </div>
        {now.bill === 'share' ? (
          <TextField
            label={t('core.deal.base')}
            placeholder={t('core.deal.base_example')}
            autoComplete="off"
            maxLength={160}
            value={now.base}
            onChange={(event) => set({ base: event.target.value })}
          />
        ) : (
          <OthersField value={now.money === 'others'} onChange={(on) => set({ money: on ? 'others' : 'agency' })} />
        )}
        {templates.length > 0 && now.money === 'agency' && (
          <SelectField
            label={t('core.services.template')}
            hint={t('core.services.template_help')}
            value={templates.some((one) => one.value === now.template) ? now.template : ''}
            onChange={(event) => set({ template: event.target.value })}
          >
            <option value="">{t('core.services.template_none')}</option>
            {templates.map((one) => (
              <option key={one.value} value={one.value}>
                {one.text}
              </option>
            ))}
          </SelectField>
        )}
        <div className="space-y-5 border-t border-[var(--border-subtle)] pt-5">
          <p className={`text-xs ${MUTED}`}>{t('core.services.scope_help')}</p>
          <ScopeFields scope={now} onChange={set} />
        </div>
      </form>
    </Drawer>
  );
}
