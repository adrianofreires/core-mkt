import { useState } from 'react';
import { usePage } from '@inertiajs/react';
import { Button, IconButton, IconX, TextAreaField, TextField, t } from '../../../web/ui-kit';
import { PhotoField } from '../components/PhotoField';
import { clock, currencyWords, readMoney, writeMoney } from '../hours/time';
import { MAX_RATE, PastQuestion } from '../hours/ValueDialog';
import type { SharedProps } from '../layouts/AgencyLayout';
import { INPUT } from '../records/look';
import type { Limits, StaffProfile, Terms } from './types';

/** What the form of a profile sends: form.Profile. */
export type ProfileDraft = {
  jobTitle: string;
  phone: string;
  links: string[];
  signature: string;
  /** A new image, as a data URL. */
  photo: string;
  removePhoto: boolean;
};

export const draftOf = ({ jobTitle, phone, links, signature }: StaffProfile): ProfileDraft => ({
  jobTitle,
  phone,
  links,
  signature,
  photo: '',
  removePhoto: false,
});

interface PartProps {
  value: ProfileDraft;
  errors: Record<string, string>;
  limits: Limits;
  set: (part: Partial<ProfileDraft>) => void;
}

/** The photo that the person has or chose. */
export function ProfilePhoto({ value, errors, set, name, saved }: PartProps & { name: string; saved: string }) {
  return (
    <PhotoField
      name={name}
      image={value.photo || (value.removePhoto ? '' : saved)}
      error={errors.photo}
      // Without a photo there is nothing to take away.
      onChange={(photo) => set({ photo, removePhoto: !photo && saved !== '' })}
    />
  );
}

/** What the person does, and how to reach them. */
export function ContactFields({ value, errors, limits, set }: PartProps) {
  return (
    <>
      <div className="grid items-start gap-5 sm:grid-cols-2">
        <TextField
          label={t('core.member.job_title')}
          hint={t('core.member.job_title_help')}
          autoComplete="organization-title"
          maxLength={limits.jobTitle}
          value={value.jobTitle}
          error={errors.jobTitle}
          onChange={(event) => set({ jobTitle: event.target.value })}
        />
        <TextField
          label={t('core.clients.phone')}
          type="tel"
          dir="ltr"
          autoComplete="off"
          maxLength={limits.phone}
          value={value.phone}
          error={errors.phone}
          onChange={(event) => set({ phone: event.target.value })}
        />
      </div>
      <fieldset className="space-y-2">
        <legend className="mb-1.5 text-sm font-medium">{t('core.member.links')}</legend>
        {value.links.map((link, index) => (
          <div key={index} className="flex gap-2">
            <input
              type="url"
              dir="ltr"
              autoComplete="off"
              maxLength={300}
              aria-label={t('core.member.link_number', { number: index + 1 })}
              aria-invalid={!!errors.links}
              placeholder={t('core.member.link_example')}
              value={link}
              onChange={(event) =>
                set({ links: value.links.map((one, other) => (other === index ? event.target.value : one)) })
              }
              className={`flex-1 placeholder:text-[var(--text-secondary)] ${INPUT}`}
            />
            <IconButton
              label={t('core.member.link_remove', { number: index + 1 })}
              onClick={() => set({ links: value.links.filter((_, other) => other !== index) })}
            >
              <IconX />
            </IconButton>
          </div>
        ))}
        {errors.links && (
          <p role="alert" className="text-xs text-[var(--status-danger)]">
            {errors.links}
          </p>
        )}
        {value.links.length < limits.links && (
          <Button onClick={() => set({ links: [...value.links, ''] })}>{t('core.member.link_add')}</Button>
        )}
      </fieldset>
    </>
  );
}

export function SignatureField({ value, errors, limits, set }: PartProps) {
  return (
    <TextAreaField
      label={t('core.member.signature_text')}
      hint={t('core.member.signature_help')}
      rows={4}
      maxLength={limits.signature}
      value={value.signature}
      error={errors.signature}
      onChange={(event) => set({ signature: event.target.value })}
    />
  );
}

const MAX_WEEK = 80;

/** The working week and the value of the hour, with what the server gets, or null while something is wrong. */
export function useTerms(terms: Terms, name: string) {
  const { agency, errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { rate, logged } = terms;
  const [typedWeek, setWeek] = useState(String(terms.week / 60));
  const [typedRate, setRate] = useState(writeMoney(rate ?? 0, agency.currency));
  // Time that never had a value takes the first one. After that, the past stays as it is.
  const [chosen, setChosen] = useState<boolean>();
  const past = chosen ?? !rate;

  const week = Number(typedWeek.replace(',', '.'));
  const weekFits = typedWeek.trim() !== '' && week >= 0 && week <= MAX_WEEK;
  const typed = readMoney(typedRate, agency.currency);
  const rateFits = typed !== undefined && typed <= MAX_RATE;
  const asks = rate !== undefined && rateFits && typed !== rate && logged > 0;
  const sent = { week: Math.round(week * 60), ...(rate !== undefined && { rate: typed ?? 0 }), past: asks && past };

  return {
    sent: weekFits && rateFits ? sent : null,
    fields: (
      <>
        <div className="grid items-start gap-5 sm:grid-cols-2">
          <TextField
            label={t('core.team.week_hours')}
            hint={t('core.team.week_help')}
            inputMode="decimal"
            autoComplete="off"
            value={typedWeek}
            error={weekFits ? errors.week : t('core.hours.week_invalid', { max: MAX_WEEK })}
            onChange={(event) => setWeek(event.target.value)}
          />
          {rate !== undefined && (
            <TextField
              label={t('core.hours.rate_in', { currency: currencyWords(agency.currency) })}
              hint={t('core.team.rate_help')}
              inputMode="decimal"
              dir="ltr"
              autoComplete="off"
              value={typedRate}
              error={rateFits ? errors.rate : t('core.hours.rate_invalid')}
              onChange={(event) => setRate(event.target.value)}
            />
          )}
        </div>
        {asks && (
          <PastQuestion
            time={clock(logged)}
            person={name}
            value={past}
            onChange={setChosen}
            change={rate ? t('core.hours.past_change') : t('core.hours.past_first')}
          />
        )}
      </>
    ),
  };
}
