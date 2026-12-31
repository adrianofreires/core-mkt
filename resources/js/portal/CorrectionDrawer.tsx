import { useForm } from '@inertiajs/react';
import { Notice, TextAreaField, TextField, t, type Format } from '../../../web/ui-kit';
import { RegionField } from '../clients/RegionField';
import type { Details } from '../clients/country';
import { useNumbers, type Numbered } from '../clients/useNumbers';
import { FormFields } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { FormDrawer } from '../records/FormDrawer';
import { H2, MUTED } from '../records/look';
import { changesOf, type Company, type TextName } from './company';
import { PORTAL_COMPANY } from './look';

const MOST = { name: 160, legalName: 160, document: 40, email: 254, phone: 40, website: 300 };

/** Asks the agency to correct something. Only what the person changed goes. */
export function CorrectionDrawer({ company, onClose }: { company: Company; onClose: () => void }) {
  const { values, custom: fields, pack: country } = company.form;
  const custom = fields.map((one) => ({ ...one, group: '' }));
  const first = valuesOf(custom);
  const form = useForm({ text: values as Record<TextName, string>, custom: first, note: '' });
  const { text } = form.data;
  const errors = form.errors as Record<string, string | undefined>;
  const pack = country ? { ...country, lookups: [], identityCard: '' } : undefined;
  const set = (part: Partial<Record<TextName, string>>) =>
    form.setData((now) => ({ ...now, text: { ...now.text, ...part } }));
  const numbers = useNumbers({
    pack,
    data: text as Details & { document: string },
    had: { document: values.document ?? '', postalCode: values.postalCode ?? '' },
    set,
  });
  const field = (name: TextName) => ({
    name,
    autoComplete: 'off',
    maxLength: MOST[name as keyof typeof MOST] ?? 160,
    value: text[name],
    error: errors[name],
    onChange: (event: { target: { value: string } }) => set({ [name]: event.target.value }),
  });
  const numbered = (name: Numbered, format: Format) =>
    numbers.field(name, format, { name, error: errors[name], onChange: (value) => set({ [name]: value }) });
  const paper = pack?.documents?.[0];
  const changed = {
    text: changesOf(values as Record<string, string>, text),
    custom: changesOf(first, form.data.custom),
  };
  // An address is one thing for whoever reads it, whatever part of it changes.
  const places = new Set(Object.keys(changed.text).map((name) => (name in MOST ? name : 'address')));
  const count = places.size + Object.keys(changed.custom).length;

  return (
    <FormDrawer
      title={t('core.company.ask')}
      submitLabel={t('core.company.ask_submit')}
      processing={form.processing}
      dirty={count > 0 || form.data.note.trim() !== ''}
      onClose={onClose}
      onSubmit={() => {
        numbers.leave();
        form.transform(({ note }) => ({ ...changed, note }) as unknown as typeof form.data);
        form.post(`${PORTAL_COMPANY}/corrections`, { preserveScroll: true, preserveState: true, onSuccess: onClose });
      }}
      extra={
        <span role="status" className={`text-[13px] ${MUTED}`}>
          {count > 0 && t('core.company.changed_count', { count })}
        </span>
      }
    >
      <p className="text-start text-sm">{t('core.company.ask_help')}</p>
      {errors.form && <Notice tone="danger">{errors.form}</Notice>}
      <TextField label={t('core.clients.name')} {...field('name')} />
      {values.legalName !== undefined && <TextField label={t('core.clients.legal_name')} {...field('legalName')} />}
      {paper ? (
        numbered('document', paper)
      ) : (
        <TextField label={t('core.clients.document')} dir="ltr" {...field('document')} />
      )}
      <div className="grid items-start gap-5 sm:grid-cols-2">
        <TextField label={t('core.clients.email')} type="email" dir="ltr" {...field('email')} />
        <TextField label={t('core.clients.phone')} type="tel" dir="ltr" {...field('phone')} />
      </div>
      <TextField label={t('core.clients.website')} type="url" dir="ltr" {...field('website')} />
      <section className="space-y-4 border-t border-[var(--border-subtle)] pt-5 text-start">
        <h3 className={H2}>{t('core.clients.address')}</h3>
        <div className="grid items-start gap-5 sm:grid-cols-2">
          {pack?.postalCode ? (
            numbered('postalCode', pack.postalCode)
          ) : (
            <TextField label={t('core.clients.postal_code')} {...field('postalCode')} />
          )}
          <TextField label={t('core.clients.street')} {...field('street')} />
          <TextField label={t('core.clients.number')} {...field('number')} />
          <TextField label={t('core.clients.extra')} {...field('extra')} />
          <TextField label={t('core.clients.district')} {...field('district')} />
          <TextField label={t('core.clients.city')} {...field('city')} />
          <RegionField pack={pack} {...field('region')} />
        </div>
      </section>
      {custom.length > 0 && (
        <div className="grid gap-5 border-t border-[var(--border-subtle)] pt-5 sm:grid-cols-2">
          <FormFields
            form={custom}
            fields={custom}
            values={form.data.custom}
            errors={form.errors as Record<string, string>}
            onChange={(name, value) => form.setData((now) => ({ ...now, custom: { ...now.custom, [name]: value } }))}
          />
        </div>
      )}
      <TextAreaField
        label={t('core.portal_accesses.optional', { label: t('core.company.note') })}
        rows={3}
        maxLength={1000}
        value={form.data.note}
        error={errors.note}
        onChange={(event) => form.setData('note', event.target.value)}
      />
    </FormDrawer>
  );
}
