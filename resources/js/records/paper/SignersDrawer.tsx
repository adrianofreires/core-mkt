import { useState, type ReactNode } from 'react';
import { Link, router } from '@inertiajs/react';
import { Button, Drawer, IconButton, IconX, Notice, SelectField, TextField, t } from '../../../../web/ui-kit';
import { COMPANIES } from '../../settings/companies';
import { H2, MUTED } from '../look';
import { inTurn } from '../queue';
import { DocumentField } from './PersonField';
import type { Party, PaperSigners, Side, Signer } from './paper';

const MOST: Record<Side, number> = { agency: 6, client: 6, witness: 2 };
const blank = (side: Side): Signer => ({
  side,
  signer: '',
  contact: '',
  name: '',
  job: '',
  email: '',
  document: '',
});

interface SignersDrawerProps {
  address: string;
  signers: PaperSigners;
  client: Party | null;
  manages: boolean;
  onClose: () => void;
}

/** Who signs a text: people of the agency, people of the client, and the witnesses. */
export function SignersDrawer({ address, signers, client, manages, onClose }: SignersDrawerProps) {
  const [rows, setRows] = useState<Record<Side, Signer[]>>(() => ({
    agency: signers.agency.length > 0 ? signers.agency : [blank('agency')],
    client: signers.client.length > 0 ? signers.client : [blank('client')],
    witness: signers.witness.length === 0 && signers.wants ? [blank('witness'), blank('witness')] : signers.witness,
  }));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const set = (side: Side, next: Signer[]) => {
    setErrors({});
    setRows((now) => ({ ...now, [side]: next }));
  };
  const change = (side: Side, at: number, part: Partial<Signer>) =>
    set(
      side,
      rows[side].map((one, other) => (other === at ? { ...one, ...part } : one)),
    );
  // Who was left empty does not sign.
  const kept = {
    agency: rows.agency.filter(({ signer }) => signer),
    client: rows.client.filter((one) => one.name || one.job || one.email || one.document),
    witness: rows.witness.filter((one) => one.name || one.email || one.document),
  };
  const save = () => {
    setBusy(true);
    inTurn((done) =>
      router.put(
        `${address}/paper/signers`,
        { signers: [...kept.agency, ...kept.client, ...kept.witness].map((one) => ({ ...one })) },
        {
          preserveScroll: true,
          preserveState: true,
          onSuccess: onClose,
          onError: setErrors,
          onFinish: () => {
            setBusy(false);
            done();
          },
        },
      ),
    );
  };
  const wrong = (side: Side, one: Signer, field: string) =>
    errors[`${side}.${(kept[side] as Signer[]).indexOf(one)}.${field}`];
  const add = (side: Side, label: string) =>
    rows[side].length < MOST[side] && (
      <Button onClick={() => set(side, [...rows[side], blank(side)])} className="min-h-10">
        {label}
      </Button>
    );
  const remove = (side: Side, at: number) => (
    <IconButton
      label={t('core.paper.remove_signer', { number: at + 1 })}
      onClick={() =>
        set(
          side,
          rows[side].filter((_, other) => other !== at),
        )
      }
    >
      <IconX />
    </IconButton>
  );
  /** The fields of somebody that the agency writes about. */
  const about = (side: 'client' | 'witness', one: Signer, at: number) => (
    <div className="grid items-start gap-4 sm:grid-cols-2">
      {side === 'client' && (
        <TextField
          label={t('core.companies.position')}
          autoComplete="off"
          maxLength={160}
          value={one.job}
          error={wrong(side, one, 'job')}
          onChange={(event) => change(side, at, { job: event.target.value })}
        />
      )}
      <DocumentField
        key={`${at}-${one.contact}`}
        label={signers.document}
        format={signers.format}
        value={one.document}
        had={signers[side][at]?.document ?? ''}
        error={wrong(side, one, 'document')}
        onChange={(document) => change(side, at, { document })}
      />
      <div className={side === 'client' ? 'sm:col-span-2' : ''}>
        <TextField
          label={t('core.clients.email')}
          type="email"
          dir="ltr"
          autoComplete="off"
          maxLength={254}
          value={one.email}
          error={wrong(side, one, 'email')}
          onChange={(event) => change(side, at, { email: event.target.value })}
        />
      </div>
    </div>
  );

  return (
    <Drawer
      title={t('core.paper.signers')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={busy} onClick={save}>
            {t('core.records.save')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <form
        noValidate
        className="space-y-6"
        onSubmit={(event) => {
          event.preventDefault();
          save();
        }}
      >
        {errors.signers && <Notice tone="danger">{errors.signers}</Notice>}
        <Part title={t('core.paper.side_agency')}>
          {signers.colleagues.length === 0 ? (
            <p className="text-sm">{t('core.paper.no_colleague', { company: signers.company || '—' })}</p>
          ) : (
            rows.agency.map((one, at) => (
              <div key={at} className="flex items-end gap-2">
                <div className="min-w-0 flex-1">
                  <SelectField
                    label={at === 0 ? t('core.paper.who') : t('core.paper.who_number', { number: at + 1 })}
                    value={one.signer}
                    onChange={(event) => change('agency', at, { signer: event.target.value })}
                  >
                    <option value="">{t('core.sign.nobody_agency')}</option>
                    {signers.colleagues
                      .filter(({ id }) => id === one.signer || !rows.agency.some(({ signer }) => signer === id))
                      .map(({ id, name, position, expired }) => (
                        <option key={id} value={id}>
                          {[name, position].filter(Boolean).join(', ')}
                          {expired ? ` (${t('core.paper.expired')})` : ''}
                        </option>
                      ))}
                  </SelectField>
                </div>
                {at > 0 && remove('agency', at)}
              </div>
            ))
          )}
          <p className={`text-xs ${MUTED}`}>{t('core.sign.nobody_agency_help')}</p>
          <p className={`text-xs ${MUTED}`}>
            {manages ? (
              <Link href={COMPANIES} className="underline underline-offset-4">
                {t('core.paper.colleagues_change')}
              </Link>
            ) : (
              t('core.paper.colleagues_help')
            )}
          </p>
          {rows.agency.length < signers.colleagues.length && add('agency', t('core.paper.add_signer'))}
        </Part>
        <Part title={t('core.paper.side_client')}>
          {rows.client.map((one, at) => (
            <div key={at} className="space-y-4 border-t border-[var(--border-subtle)] pt-4 first:border-0 first:pt-0">
              <div className="flex items-end gap-2">
                <div className="min-w-0 flex-1 space-y-4">
                  {signers.contacts.length > 0 && (
                    <SelectField
                      label={at === 0 ? t('core.paper.who') : t('core.paper.who_number', { number: at + 1 })}
                      value={one.contact}
                      onChange={(event) => {
                        const contact = signers.contacts.find(({ id }) => id === event.target.value);
                        change('client', at, {
                          contact: contact?.id ?? '',
                          name: contact?.name ?? '',
                          job: contact?.job ?? '',
                          email: contact?.email ?? '',
                          document: contact?.document ?? '',
                        });
                      }}
                    >
                      <option value="">{t('core.paper.someone_else')}</option>
                      {signers.contacts.map((contact) => (
                        <option key={contact.id} value={contact.id}>
                          {contact.name}
                        </option>
                      ))}
                    </SelectField>
                  )}
                  {!one.contact && (
                    <TextField
                      label={t('core.companies.full_name')}
                      autoComplete="off"
                      maxLength={160}
                      value={one.name}
                      error={wrong('client', one, 'name')}
                      onChange={(event) => change('client', at, { name: event.target.value })}
                    />
                  )}
                </div>
                {at > 0 && remove('client', at)}
              </div>
              {about('client', one, at)}
            </div>
          ))}
          {signers.contacts.length > 0 && client?.edits && !client.lead && (
            <p className={`text-xs ${MUTED}`}>{t('core.paper.contact_kept')}</p>
          )}
          {add('client', t('core.paper.add_signer'))}
        </Part>
        <Part title={t('core.paper.side_witness')} help={t('core.paper.witness_help')}>
          {rows.witness.map((one, at) => (
            <div key={at} className="space-y-4 border-t border-[var(--border-subtle)] pt-4 first:border-0 first:pt-0">
              <div className="flex items-end gap-2">
                <div className="min-w-0 flex-1">
                  <TextField
                    label={t('core.companies.full_name')}
                    autoComplete="off"
                    maxLength={160}
                    value={one.name}
                    error={wrong('witness', one, 'name')}
                    onChange={(event) => change('witness', at, { name: event.target.value })}
                  />
                </div>
                {remove('witness', at)}
              </div>
              {about('witness', one, at)}
            </div>
          ))}
          {add('witness', t('core.paper.add_witness'))}
        </Part>
        <button type="submit" hidden />
      </form>
    </Drawer>
  );
}

function Part({ title, help, children }: { title: string; help?: string; children: ReactNode }) {
  return (
    <section className="space-y-4 border-t border-[var(--border-subtle)] pt-5 first:border-0 first:pt-0">
      <div className="space-y-1">
        <h3 className={H2}>{title}</h3>
        {help && <p className={`text-xs ${MUTED}`}>{help}</p>}
      </div>
      {children}
    </section>
  );
}
