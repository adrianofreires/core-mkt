import { useState } from 'react';
import { Link, useForm } from '@inertiajs/react';
import { CheckboxField, Notice, TextAreaField, TextField, formatList, t } from '../../../../web/ui-kit';
import type { Comment } from '../comments/talk';
import { FormDrawer } from '../FormDrawer';
import { H2, MUTED } from '../look';
import { Wrong } from './dialogs';
import { FOCUS, PLAIN_LINK, Small } from './Picture';
import type { Approver, Outward, Version } from './review';

/** How the client reads who of the team writes, below a field. */
export const signed = (what: 'out_signed' | 'out_reads', { names }: Outward, agency: string) =>
  names ? t(`core.reviews.${what}_name`) : t(`core.reviews.${what}_team`, { team: t('core.showing.team', { agency }) });

/** How the version reaches somebody. */
const heardBy = ({ way, hears }: Approver) => {
  const by = way === 'link' ? 'core.reviews.out_by_link' : 'core.reviews.out_by_portal';

  return t(hears === 'mail' ? by : (`${by}_${hears}` as const));
};

interface SendDrawerProps {
  address: string;
  title: string;
  client: Outward;
  version: Version;
  /** What the team has not resolved. */
  open: Comment[];
  agency: string;
  onClose: () => void;
}

/** Sends an approved version to the client: who answers, until when, and with which message (EM-91). */
export function SendDrawer({ address, title, client, version, open, agency, onClose }: SendDrawerProps) {
  const all = client.approvers ?? [];
  const able = all.filter(({ way }) => way);
  const before = client.chosen;
  const [none, setNone] = useState(false);
  const form = useForm<{
    to: string[];
    all: boolean;
    due: string;
    message: string;
    seen: number;
    form?: string;
    conflict?: string;
  }>({
    to: able.filter(({ id }) => !before?.length || before.includes(id)).map(({ id }) => id),
    all: !!client.needsAll,
    due: '',
    message: '',
    seen: version.number,
  });
  const { to } = form.data;
  const why = (reason: NonNullable<Approver['why']>) => all.filter((one) => one.why === reason).map(({ name }) => name);

  return (
    <FormDrawer
      title={t('core.reviews.out_send')}
      submitLabel={t('core.reviews.out_send')}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() => {
        if (to.length === 0) return setNone(true);
        form.transform((data) => ({ ...data, all: data.all && data.to.length > 1 }));
        form.post(`${address}/client`, { preserveScroll: true, preserveState: true, onSuccess: onClose });
      }}
    >
      {(form.errors.form || form.errors.conflict) && (
        <Notice tone="danger">{form.errors.form || form.errors.conflict}</Notice>
      )}
      <div className="flex items-center gap-3">
        <Small src={version.items[0]?.thumbnail} kind={version.items[0]?.kind} className="h-16 w-14" />
        <div className="min-w-0">
          <p className="text-sm font-medium break-words">{title}</p>
          <p className={`text-xs ${MUTED}`}>
            {t('core.reviews.out_version', { version: version.number, client: client.name })}
          </p>
        </div>
      </div>
      <fieldset className="space-y-3">
        <legend className="mb-3 text-sm font-medium">{t('core.reviews.out_who')}</legend>
        {able.map((one) => (
          <CheckboxField
            key={one.id}
            label={one.name}
            hint={[one.jobTitle, heardBy(one)].filter(Boolean).join(' · ')}
            checked={to.includes(one.id)}
            onChange={(event) => {
              setNone(false);
              form.setData(
                'to',
                able.map(({ id }) => id).filter((id) => (id === one.id ? event.target.checked : to.includes(id))),
              );
            }}
          />
        ))}
        {able.length === 0 && <p className="text-sm">{t('core.reviews.out_no_one')}</p>}
        <Wrong text={none ? t('core.reviews.out_nobody') : (form.errors.to ?? '')} />
        {(['suspended', 'links_off', 'no_email', 'closed'] as const).map(
          (reason) =>
            why(reason).length > 0 && (
              <p key={reason} className={`text-xs ${MUTED}`}>
                {t(`core.reviews.out_why_${reason}`, { names: formatList(why(reason)) })}
              </p>
            ),
        )}
        {client.id && (
          <p className="text-xs">
            <Link href={`/app/clients/${client.id}/contacts`} className={PLAIN_LINK}>
              {t('core.reviews.out_choose')}
            </Link>
          </p>
        )}
      </fieldset>
      {to.length > 1 && (
        <fieldset>
          <legend className="mb-1 text-sm font-medium">{t('core.reviews.out_rule')}</legend>
          {[false, true].map((every) => (
            <label key={String(every)} className="flex items-start gap-3 py-1 text-sm">
              <input
                type="radio"
                name="rule"
                checked={form.data.all === every}
                onChange={() => form.setData('all', every)}
                className={`mt-0.5 size-4 shrink-0 accent-[var(--accent-solid)] ${FOCUS}`}
              />
              {every ? t('core.reviews.out_all', { count: to.length }) : t('core.reviews.out_one')}
            </label>
          ))}
        </fieldset>
      )}
      <TextField
        label={t('core.reviews.out_due')}
        type="date"
        min={client.today}
        value={form.data.due}
        error={form.errors.due}
        onChange={(event) => form.setData('due', event.target.value)}
      />
      <TextAreaField
        label={t('core.reviews.out_message')}
        rows={3}
        maxLength={client.max}
        value={form.data.message}
        error={form.errors.message}
        hint={signed('out_signed', client, agency)}
        onChange={(event) => form.setData('message', event.target.value)}
      />
      <section className="space-y-1.5 rounded-md bg-[var(--surface-subtle)] p-4 text-sm">
        <h3 className={H2}>{t('core.reviews.out_gets')}</h3>
        <p>
          {t('core.reviews.out_gets_what', {
            count: version.items.length,
            caption: String(!!version.caption && version.items.length > 0),
            version: version.number,
          })}
        </p>
        <p className={MUTED}>{t('core.reviews.out_keeps', { count: open.length })}</p>
      </section>
    </FormDrawer>
  );
}
