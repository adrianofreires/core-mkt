import { useEffect, useRef, useState } from 'react';
import { router } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Drawer,
  FormatField,
  SelectField,
  TextField,
  checkNumber,
  moduleText,
  numberKey,
  t,
} from '../../../web/ui-kit';
import type { Pack } from '../clients/country';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { MUTED } from '../records/look';
import { COMPANIES, personDocument, type Colleague, type Signer, type SignerDetails } from './companies';

const EMPTY: SignerDetails = {
  member: '',
  name: '',
  position: '',
  email: '',
  signs: true,
  until: '',
  document: '',
  identityCard: '',
  identityIssuer: '',
  nationality: '',
  maritalStatus: '',
  profession: '',
  address: '',
};

interface SignerDrawerProps {
  /** The ID of the company, which is already saved. */
  company: string;
  /** Without it, a new one. */
  signer?: Signer;
  /** The first of a company is who signs for it. */
  first: boolean;
  /** The pack of the country of the company. */
  pack?: Pack;
  team: Colleague[];
  /** Where to start to write. */
  focus?: keyof SignerDetails;
  onClose: () => void;
}

/** Who answers for a company, and how they appear in the text of a contract. */
export function SignerDrawer({ company, signer, first, pack, team, focus, onClose }: SignerDrawerProps) {
  const [now, setNow] = useState<SignerDetails>(() => {
    if (!signer) return { ...EMPTY, signs: first };
    const { id: _, expired: _expired, gone: _gone, ...details } = signer;

    return details;
  });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [left, setLeft] = useState(false);
  const [removing, setRemoving] = useState(false);
  const body = useRef<HTMLFormElement>(null);
  const paper = personDocument(pack);
  const path = `${COMPANIES}/${company}/signers`;
  const wrong = !!paper && !!numberKey(now.document) && checkNumber(paper, now.document) === null;
  const kept = wrong && numberKey(now.document) === numberKey(signer?.document ?? '');

  useEffect(() => {
    if (focus) body.current?.querySelector<HTMLInputElement>(`[name="${focus}"]`)?.focus();
  }, [focus]);

  const set = (part: Partial<SignerDetails>) => {
    setErrors((was) => Object.fromEntries(Object.entries(was).filter(([name]) => !(name in part))));
    setNow((was) => ({ ...was, ...part }));
  };
  const text = (name: Exclude<keyof SignerDetails, 'signs'>, maxLength = 160) => ({
    name,
    autoComplete: 'off',
    maxLength,
    value: now[name],
    error: errors[name],
    onChange: (event: { target: { value: string } }) => set({ [name]: event.target.value }),
  });
  const visit = {
    preserveScroll: true,
    onStart: () => setBusy(true),
    onFinish: () => setBusy(false),
    onSuccess: onClose,
    onError: setErrors,
  };
  const save = () => {
    setLeft(true);
    if (!now.name.trim()) {
      setErrors({ name: t('core.form.required') });
      return;
    }
    if (wrong && !kept) return;
    if (signer) router.put(`${path}/${signer.id}`, { ...now }, visit);
    else router.post(path, { ...now }, visit);
  };

  if (signer && removing) {
    return (
      <ConfirmDialog
        title={t('core.companies.remove_question', { name: signer.name })}
        confirmLabel={t('core.companies.remove')}
        onConfirm={() => router.delete(`${path}/${signer.id}`, { preserveScroll: true, onSuccess: onClose })}
        onClose={() => setRemoving(false)}
      >
        <p className="text-sm">{t('core.companies.remove_help')}</p>
      </ConfirmDialog>
    );
  }

  return (
    <Drawer
      title={signer ? signer.name : t('core.companies.new_signer')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={busy} onClick={save}>
            {t('core.records.save')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          {signer && (
            <Button variant="ghost" className="ms-auto" disabled={busy} onClick={() => setRemoving(true)}>
              {t('core.companies.remove')}
            </Button>
          )}
        </>
      }
    >
      <form
        ref={body}
        noValidate
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          save();
        }}
      >
        <SelectField
          label={t('core.companies.member')}
          hint={t('core.companies.member_help')}
          name="member"
          value={now.member}
          error={errors.member}
          onChange={(event) => {
            const person = team.find((one) => one.id === event.target.value);
            set({
              member: event.target.value,
              ...(person && !now.name.trim() && { name: person.name }),
              ...(person && !now.email.trim() && { email: person.email }),
            });
          }}
        >
          <option value="">{t('core.companies.no_member')}</option>
          {signer?.gone && <option value={signer.member}>{t('core.companies.gone', { name: signer.name })}</option>}
          {team.map((one) => (
            <option key={one.id} value={one.id}>
              {one.name}
            </option>
          ))}
        </SelectField>
        <TextField label={t('core.companies.full_name')} {...text('name')} />
        <div className="grid items-start gap-5 sm:grid-cols-2">
          <TextField
            label={t('core.companies.position')}
            hint={t('core.companies.position_help')}
            {...text('position')}
          />
          <TextField label={t('core.clients.email')} type="email" dir="ltr" {...text('email', 254)} />
        </div>
        <CheckboxField
          label={t('core.companies.signs')}
          hint={t('core.companies.signs_help')}
          checked={now.signs}
          onChange={(event) => set({ signs: event.target.checked })}
        />
        <TextField
          label={t('core.companies.until')}
          type="date"
          hint={t('core.companies.until_help')}
          {...text('until')}
        />
        <section className="space-y-5 border-t border-[var(--border-subtle)] pt-5">
          <div className="space-y-1">
            <h3 className="text-sm font-medium">{t('core.companies.in_text')}</h3>
            <p className={`text-xs ${MUTED}`}>{t('core.companies.in_text_help')}</p>
          </div>
          {paper ? (
            <FormatField
              label={moduleText(paper.label)}
              {...text('document', 40)}
              format={paper}
              error={wrong && !kept && left ? moduleText(`${paper.label}_wrong`) : errors.document}
              hint={kept ? moduleText(`${paper.label}_kept`) : undefined}
              onBlur={() => setLeft(true)}
              onChange={(document) => {
                setLeft(false);
                set({ document });
              }}
            />
          ) : (
            <TextField label={t('core.companies.person_document')} dir="ltr" {...text('document', 40)} />
          )}
          {pack?.identityCard && (
            <div className="grid items-start gap-5 sm:grid-cols-2">
              <TextField
                label={t('core.companies.optional', { name: moduleText(pack.identityCard) })}
                dir="ltr"
                {...text('identityCard', 40)}
              />
              <TextField
                label={t('core.companies.optional', {
                  name: moduleText(`${pack.identityCard}_issuer`),
                })}
                hint={moduleText(`${pack.identityCard}_issuer_help`)}
                {...text('identityIssuer', 40)}
              />
            </div>
          )}
          <div className="grid items-start gap-5 sm:grid-cols-2">
            <TextField label={t('core.companies.nationality')} {...text('nationality')} />
            <TextField label={t('core.companies.marital_status')} {...text('maritalStatus')} />
          </div>
          <TextField label={t('core.companies.profession')} {...text('profession')} />
          <TextField label={t('core.companies.home')} {...text('address', 300)} />
          <p className={`text-xs ${MUTED}`}>{t('core.companies.personal')}</p>
        </section>
        <button type="submit" hidden />
      </form>
    </Drawer>
  );
}
