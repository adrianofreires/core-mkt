import type { FormEvent } from 'react';
import { Link, useForm } from '@inertiajs/react';
import { Button, t } from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { CARD, H2, LINK, MUTED } from '../records/look';
import type { Field } from '../records/types';
import { ContactFields, ProfilePhoto, SignatureField, draftOf, useTerms } from '../team/fields';
import type { Limits, Member, Terms } from '../team/types';

interface MemberFormProps {
  member: Member;
  profile: Terms;
  /** The fields that the agency created. */
  customFields: Field[];
  limits: Limits;
}

const PART = `${CARD} space-y-5 p-5`;

/** What the agency knows about someone of its team. Their name and e-mail are of their own account. */
export default function MemberForm({ member, profile, customFields, limits }: MemberFormProps) {
  const path = `/app/team/${member.id}`;
  const form = useForm({ ...draftOf(member), custom: valuesOf(customFields) });
  const terms = useTerms(profile, member.name);
  const errors = form.errors as Record<string, string>;
  const part = {
    value: form.data,
    errors,
    limits,
    set: (some: Partial<typeof form.data>) => form.setData((now) => ({ ...now, ...some })),
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!terms.sent) return;
    form.transform((data) => ({ ...data, ...terms.sent }));
    form.put(`${path}/profile`, { preserveScroll: 'errors' });
  };

  return (
    <AgencyLayout title={t('core.member.edit_named', { name: member.name })}>
      <form noValidate onSubmit={submit} className="max-w-3xl space-y-5">
        <Link href={path} className={`block w-fit text-start text-sm underline ${MUTED}`}>
          {t('core.clients.back_to', { name: member.name })}
        </Link>
        <section className={PART}>
          <h2 className={H2}>{t('core.member.group_person')}</h2>
          <ProfilePhoto {...part} name={member.name} saved={member.photo} />
          <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-[13px]">
            {member.self
              ? t('core.member.name_is_yours')
              : t('core.member.name_is_theirs', { name: member.name, email: member.email })}
          </p>
          <ContactFields {...part} />
        </section>
        <section className={PART}>
          <h2 className={H2}>{t('core.member.signature')}</h2>
          <SignatureField {...part} />
        </section>
        <section className={PART}>
          <h2 className={H2}>{t('core.member.terms')}</h2>
          {terms.fields}
        </section>
        <section className={PART}>
          <div>
            <h2 className={H2}>{t('core.fields.title')}</h2>
            <p className={`text-[13px] ${MUTED}`}>{t('core.member.fields_seen_by')}</p>
          </div>
          {customFields.length > 0 && (
            <div className="grid gap-5 sm:grid-cols-2">
              <FormFields
                form={customFields}
                fields={customFields}
                values={form.data.custom}
                errors={errors}
                onChange={(name, value) =>
                  form.setData((now) => ({ ...now, custom: { ...now.custom, [name]: value } }))
                }
              />
            </div>
          )}
          <FieldsLink kind="core.member" fields={customFields} />
        </section>
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" variant="primary" disabled={form.processing || !terms.sent}>
            {t('core.records.save')}
          </Button>
          <Link href={path} className={LINK}>
            {t('core.form.cancel')}
          </Link>
          {Object.keys(errors).length > 0 && (
            <span role="alert" className="text-xs text-[var(--status-danger)]">
              {t('core.clients.check_fields')}
            </span>
          )}
        </div>
      </form>
    </AgencyLayout>
  );
}
