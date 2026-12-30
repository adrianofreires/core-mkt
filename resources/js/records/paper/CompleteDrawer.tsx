import { useState, type ReactNode } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  Drawer,
  TextField,
  formatList,
  paperFieldName,
  t,
  type MessageKey,
  type PaperField,
} from '../../../../web/ui-kit';
import type { Address } from '../../clients/types';
import { COMPANIES } from '../../settings/companies';
import { H2, MUTED } from '../look';
import { inTurn } from '../queue';
import { DocumentField } from './PersonField';
import type { PaperPage } from './paper';

interface CompleteDrawerProps {
  /** Of the record. */
  address: string;
  page: PaperPage;
  missing: PaperField[];
  onSigners: () => void;
  onClose: () => void;
}

const PLACE: { name: keyof Address; key: MessageKey; wide?: boolean }[] = [
  { name: 'postalCode', key: 'core.clients.postal_code' },
  { name: 'street', key: 'core.clients.street', wide: true },
  { name: 'number', key: 'core.clients.number' },
  { name: 'extra', key: 'core.clients.extra' },
  { name: 'district', key: 'core.clients.district' },
  { name: 'city', key: 'core.clients.city' },
  { name: 'region', key: 'core.clients.region' },
];

/** Writes what a text lacks, each thing where it is kept: the client, who signs, the company, or the record itself. */
export function CompleteDrawer({ address, page, missing, onSigners, onClose }: CompleteDrawerProps) {
  const { client } = page;
  const [now, setNow] = useState({
    document: client?.document ?? '',
    email: client?.email ?? '',
    phone: client?.phone ?? '',
    address: client?.address,
  });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const lacks = (name: string) => missing.some((field) => field.name === name);
  const of = (where: PaperField['where']) => missing.filter((field) => field.where === where);
  const names = (fields: PaperField[]) => formatList(fields.map(paperFieldName));
  const set = (part: Partial<typeof now>) => {
    setErrors({});
    setNow((was) => ({ ...was, ...part }));
  };
  // The custom fields of the client are in their own registration.
  const custom = of('client').filter(
    ({ name }) => !['name', 'trade', 'document', 'address', 'email', 'phone'].includes(name.slice('client.'.length)),
  );
  const writes = client?.edits && of('client').length > custom.length;
  const save = () => {
    setBusy(true);
    inTurn((done) =>
      router.put(
        `${address}/paper/party`,
        {
          ...(lacks('client.document') && { document: now.document }),
          ...(lacks('client.email') && { email: now.email }),
          ...(lacks('client.phone') && { phone: now.phone }),
          ...(lacks('client.address') && { address: { ...now.address } }),
        },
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

  return (
    <Drawer
      title={t('core.paper.complete_title')}
      onClose={onClose}
      footer={
        writes && (
          <>
            <Button variant="primary" disabled={busy} onClick={save}>
              {t('core.records.save')}
            </Button>
            <Button variant="ghost" onClick={onClose}>
              {t('core.form.cancel')}
            </Button>
          </>
        )
      }
    >
      <form
        noValidate
        className="space-y-6"
        onSubmit={(event) => {
          event.preventDefault();
          if (writes) save();
        }}
      >
        {of('client').length > 0 && (
          <Part
            title={client?.name ?? t('core.paper.side_client')}
            help={client?.edits && t(client.lead ? 'core.paper.kept_in_lead' : 'core.paper.kept_in_client')}
          >
            {!client?.edits && <p className="text-sm">{t('core.paper.ask_client', { fields: names(of('client')) })}</p>}
            {writes && (
              <div className="grid items-start gap-4 sm:grid-cols-2">
                {lacks('client.document') && (
                  <div className="sm:col-span-2">
                    <DocumentField
                      label={client.label}
                      format={client.format}
                      value={now.document}
                      had={client.document}
                      error={errors.document}
                      onChange={(document) => set({ document })}
                    />
                  </div>
                )}
                {lacks('client.address') &&
                  PLACE.map(({ name, key, wide }) => (
                    <div key={name} className={wide ? 'sm:col-span-2' : ''}>
                      <TextField
                        label={t(key)}
                        autoComplete="off"
                        maxLength={160}
                        value={now.address?.[name] ?? ''}
                        error={errors[name]}
                        onChange={(event) => set({ address: { ...now.address!, [name]: event.target.value } })}
                      />
                    </div>
                  ))}
                {lacks('client.email') && (
                  <TextField
                    label={t('core.clients.email')}
                    type="email"
                    dir="ltr"
                    autoComplete="off"
                    maxLength={254}
                    value={now.email}
                    error={errors.email}
                    onChange={(event) => set({ email: event.target.value })}
                  />
                )}
                {lacks('client.phone') && (
                  <TextField
                    label={t('core.clients.phone')}
                    type="tel"
                    dir="ltr"
                    autoComplete="off"
                    maxLength={40}
                    value={now.phone}
                    error={errors.phone}
                    onChange={(event) => set({ phone: event.target.value })}
                  />
                )}
              </div>
            )}
            {client?.edits && custom.length > 0 && (
              <Elsewhere fields={names(custom)}>
                <Link href={`/app/clients/${client.id}/edit`} className="underline underline-offset-4">
                  {t('core.paper.open_client')}
                </Link>
              </Elsewhere>
            )}
          </Part>
        )}
        {of('signers').length > 0 && (
          <Part title={t('core.paper.signers')}>
            <Elsewhere fields={names(of('signers'))}>
              <Button onClick={onSigners}>{t('core.paper.choose_signers')}</Button>
            </Elsewhere>
          </Part>
        )}
        {of('company').length > 0 && (
          <Part title={page.signers.company || t('core.paper.group_agency')}>
            <Elsewhere fields={names(of('company'))}>
              {page.manages ? (
                <Link href={COMPANIES} className="underline underline-offset-4">
                  {t('core.paper.open_companies')}
                </Link>
              ) : (
                t('core.paper.ask_company')
              )}
            </Elsewhere>
          </Part>
        )}
        {of('record').length > 0 && (
          <Part title={page.title}>
            <Elsewhere fields={names(of('record'))}>
              <Link href={`${address}/edit`} className="underline underline-offset-4">
                {t('core.paper.open_record')}
              </Link>
            </Elsewhere>
          </Part>
        )}
        <button type="submit" hidden />
      </form>
    </Drawer>
  );
}

function Part({ title, help, children }: { title: string; help?: ReactNode; children: ReactNode }) {
  return (
    <section className="space-y-3 border-t border-[var(--border-subtle)] pt-5 first:border-0 first:pt-0">
      <div className="space-y-1">
        <h3 className={H2}>{title}</h3>
        {help && <p className={`text-xs ${MUTED}`}>{help}</p>}
      </div>
      {children}
    </section>
  );
}

/** What is changed in another place, and how to get there. */
function Elsewhere({ fields, children }: { fields: string; children: ReactNode }) {
  return (
    <div className="space-y-2 text-sm">
      <p>{fields}</p>
      <div>{children}</div>
    </div>
  );
}
