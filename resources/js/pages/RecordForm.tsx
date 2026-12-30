import { useState, type FormEvent } from 'react';
import { Link, useForm } from '@inertiajs/react';
import { Button, Notice, moduleText, t } from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { DealSummary } from '../deal/DealSummary';
import { readDeal, spanOf } from '../deal/deal';
import { outOfSight, useLook } from '../records/asks/asks';
import { OutlookView } from '../records/asks/OutlookView';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields } from '../records/FieldInput';
import { settle, split, valuesOf } from '../records/fields';
import { CARD, H2, MUTED } from '../records/look';
import type { Field, Kind } from '../records/types';
import { useRefill } from '../records/useRefill';

interface RecordFormProps extends Kind {
  operation: 'create' | 'edit' | 'copy';
  /** The record to change or to copy. Both are empty while creating one. */
  id: string;
  title: string;
  /** The page of the record that the new one goes in. */
  back?: { href: string } | null;
  fields: Field[];
}

/** The form of a record. The module chooses the fields, and the server checks them again. */
export default function RecordForm({
  path,
  texts,
  refills,
  looks,
  operation,
  id,
  title,
  back,
  fields: first,
}: RecordFormProps) {
  const form = useForm(valuesOf(first));
  const { fields, change } = useRefill(first, operation === 'create' ? refills : null, form);
  const values = settle(fields, form.data);
  const sections = split(fields, 'section');
  const [section, setSection] = useState(0);
  const address = id ? `${path}/${id}` : path;
  const deal = fields.find((field) => field.deal);
  const { seen, failed } = useLook(looks ? `${address}/look` : undefined, values);
  const leaves = back?.href ?? address;
  const wrong = (at: number, errors: object) => sections[at].fields.some((field) => field.name in errors);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.transform(() => ({ values }));
    const options = {
      // The person has to see what is wrong.
      onError: (errors: object) => {
        const at = sections.findIndex((_, index) => wrong(index, errors));
        if (at >= 0 && !wrong(section, errors)) setSection(at);
      },
    };
    if (operation === 'edit') form.put(address, options);
    else form.post(operation === 'copy' ? `${address}/copy` : address, options);
  };

  return (
    <AgencyLayout title={moduleText(`${texts}${operation}`)} subtitle={title || undefined}>
      <div className={deal ? 'grid items-start gap-5 lg:grid-cols-[minmax(0,48rem)_20rem]' : ''}>
        <div className="max-w-3xl min-w-0 space-y-4">
          <Link href={leaves} className={`inline-block text-sm underline ${MUTED}`}>
            {id
              ? moduleText(`${texts}back_to_one`, { name: title })
              : back
                ? t('core.records.go_back')
                : moduleText(`${texts}back`)}
          </Link>
          {outOfSight(fields, values, form.errors).map((text) => (
            <Notice key={text} tone="danger">
              {text}
            </Notice>
          ))}
          <form noValidate onSubmit={submit} className={CARD}>
            {sections.length > 1 && (
              <div
                role="group"
                aria-label={t('core.form.sections')}
                className="flex gap-1 overflow-x-auto border-b border-[var(--border-subtle)] px-3"
              >
                {sections.map((one, at) => (
                  <button
                    key={one.name}
                    type="button"
                    aria-pressed={at === section}
                    onClick={() => setSection(at)}
                    className={`inline-flex min-h-11 shrink-0 items-center gap-2 border-b-2 px-3 text-sm -outline-offset-2 ${
                      at === section
                        ? 'border-[var(--accent-solid)] font-medium'
                        : `border-transparent hover:text-[var(--text-primary)] ${MUTED}`
                    }`}
                  >
                    {moduleText(one.name)}
                    {wrong(at, form.errors) && (
                      <span className="text-xs text-[var(--status-danger)]">{t('core.form.check_section')}</span>
                    )}
                  </button>
                ))}
              </div>
            )}
            {/* Every section stays in the page, so that nothing that someone wrote is lost. */}
            {sections.map((one, at) => (
              <div key={one.name} className={at === section ? 'grid gap-5 p-5 sm:grid-cols-2' : 'hidden'}>
                <FormFields form={fields} fields={one.fields} values={values} errors={form.errors} onChange={change} />
                {at === 0 && (
                  <div className="sm:col-span-2">
                    <FieldsLink kind={texts.slice(0, -1)} fields={fields} />
                  </div>
                )}
              </div>
            ))}
            <div className="flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] px-5 py-4">
              <Button type="submit" variant="primary" disabled={form.processing}>
                {moduleText(`${texts}${operation === 'edit' ? 'save' : 'create_action'}`)}
              </Button>
              <Link
                href={leaves}
                className={`rounded-md px-3 py-2 text-sm font-medium hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)] ${MUTED}`}
              >
                {t('core.form.cancel')}
              </Link>
            </div>
          </form>
        </div>
        {looks && (
          <aside aria-labelledby="outlook" className={`${CARD} space-y-4 p-5 lg:sticky lg:top-4`}>
            <h2 id="outlook" className={H2}>
              {t('core.asks.changes')}
            </h2>
            <OutlookView seen={seen} failed={failed} />
          </aside>
        )}
        {deal && !deal.deal?.changes && (
          <DealSummary
            deal={readDeal(values[deal.name]?.[0])}
            span={spanOf(deal.deal!, values)}
            currency={values[deal.deal!.currency]?.[0] ?? ''}
          />
        )}
      </div>
    </AgencyLayout>
  );
}
