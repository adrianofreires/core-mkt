import { useMemo, useRef, useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  IconButton,
  IconChevronLeft,
  IconTrash,
  SelectField,
  Tag,
  TextField,
  formatDate,
  t,
} from '../../../web/ui-kit';
import { RegionField } from '../clients/RegionField';
import type { Pack } from '../clients/country';
import { useNumbers, type Numbered } from '../clients/useNumbers';
import { ConfirmDialog } from '../components/ConfirmDialog';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { SignerDrawer } from '../settings/SignerDrawer';
import {
  COMPANIES,
  Lacking,
  companyDocument,
  detailsOf,
  fieldOf,
  nameOfUse,
  sortedCountries,
  type Colleague,
  type Company,
  type CompanyDetails,
  type Signer,
  type SignerDetails,
  type Use,
} from '../settings/companies';
import { Row, Rows, SaveBar } from '../settings/parts';

interface SettingsCompanyProps {
  /** Null while creating one. */
  company: Company | null;
  /** There is a list to go back to. */
  listed: boolean;
  /** What a new one starts with. */
  start: { name: string; country: string };
  uses: Use[];
  team: Colleague[];
  packs: Pack[];
  countries: string[];
  maxRecords: number;
}

/** Each company is a form of its own, so that nothing of one stays when another opens. */
export default function SettingsCompany(props: SettingsCompanyProps) {
  return <CompanyForm key={props.company?.id ?? 'new'} {...props} />;
}

const LINK_BUTTON = 'rounded text-sm font-medium underline underline-offset-4 max-md:min-h-11';

function CompanyForm({ company, listed, start, uses, team, packs, countries, maxRecords }: SettingsCompanyProps) {
  const { errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const saved: CompanyDetails = company
    ? detailsOf(company)
    : {
        name: start.name,
        legalName: '',
        country: start.country,
        document: '',
        records: [],
        email: '',
        phone: '',
        postalCode: '',
        street: '',
        number: '',
        extra: '',
        district: '',
        city: '',
        region: '',
      };
  const draft = useDraft(saved);
  const { value } = draft;
  // An answer may arrive after the person wrote something else.
  const latest = useRef(draft.set);
  latest.current = draft.set;
  const [busy, setBusy] = useState(false);
  const [tried, setTried] = useState(false);
  const [signing, setSigning] = useState<{ signer?: Signer; focus?: keyof SignerDetails }>();
  const [asking, setAsking] = useState<'default' | 'archive'>();
  const form = useRef<HTMLDivElement>(null);
  const pack = packs.find(({ code }) => code === value.country);
  const paper = companyDocument(pack);
  const postal = pack?.postalCode ?? undefined;
  // What is saved, for whatever is about the saved company.
  const savedPack = packs.find(({ code }) => code === company?.country);
  const numbers = useNumbers({
    pack,
    data: value,
    had: { document: saved.document, postalCode: saved.postalCode },
    set: (part) => latest.current(part),
  });
  const path = company ? `${COMPANIES}/${company.id}` : COMPANIES;
  const options = useMemo(() => sortedCountries(countries), [countries]);

  const text = (name: Exclude<keyof CompanyDetails, 'records'>, maxLength = 160) => ({
    name,
    autoComplete: 'off',
    maxLength,
    value: value[name],
    error: errors[name],
    onChange: (event: { target: { value: string } }) => draft.set({ [name]: event.target.value }),
  });
  const numbered = (name: Numbered, hint?: string) => {
    const { value: _, ...shared } = text(name, 40);

    return numbers.field(name, name === 'document' ? paper! : postal!, {
      ...shared,
      hint,
      onChange: (now) => draft.set({ [name]: now }),
    });
  };
  const register = (at: number, part: Partial<CompanyDetails['records'][number]>) =>
    draft.set({ records: value.records.map((one, i) => (i === at ? { ...one, ...part } : one)) });
  const focusOn = (name: string) => form.current?.querySelector<HTMLInputElement>(`[name="${name}"]`)?.focus();
  const wait = { preserveScroll: true, onStart: () => setBusy(true), onFinish: () => setBusy(false) };
  const save = () => {
    setTried(true);
    numbers.leave();
    if (!value.legalName.trim()) {
      focusOn('legalName');
      return;
    }
    const visit = { ...wait, onSuccess: draft.reset };
    const body = { ...value, records: value.records.map((one) => ({ ...one })) };
    if (company) router.put(path, body, visit);
    else router.post(path, body, { ...visit, preserveScroll: false });
  };
  const fillIn = (use: Use) => {
    const field = fieldOf(use);
    if ('company' in field) focusOn(field.company);
    else {
      const signer =
        company?.signers.find(({ id }) => id === use.signer) ?? (use.signer ? undefined : company?.signers[0]);
      setSigning({ signer, focus: signer && use.signer ? field.signer : undefined });
    }
  };
  const missing = uses.filter((use) => !use.value && !use.optional).length;
  const people = [...new Set(uses.map(({ signer }) => signer))];

  return (
    <SettingsLayout
      title={listed ? (company?.name ?? t('core.companies.new')) : undefined}
      help={t(listed ? 'core.companies.one_help' : 'core.companies.help')}
      action={
        company &&
        !listed && <Button onClick={() => router.get(`${COMPANIES}/new`)}>{t('core.companies.create_other')}</Button>
      }
    >
      {listed && (
        <div className="flex flex-wrap items-center gap-3">
          <Link
            href={COMPANIES}
            className={`-ms-1 inline-flex min-h-9 items-center gap-1 rounded text-sm hover:text-[var(--text-primary)] max-md:min-h-11 ${MUTED}`}
          >
            <IconChevronLeft className="size-4 rtl:-scale-x-100" />
            {t('core.companies.back')}
          </Link>
          {company?.default && <Tag name={t('core.companies.default')} />}
          {company?.archived && <Tag name={t('core.companies.archived_one')} />}
        </div>
      )}
      <div ref={form}>
        <Rows>
          <Row title={t('core.companies.identity')} about={t('core.companies.identity_help')}>
            {paper ? (
              numbered('document')
            ) : (
              <TextField
                label={t('core.clients.document')}
                dir="ltr"
                hint={t('core.clients.document_help')}
                {...text('document', 40)}
              />
            )}
            <div role="status" className="empty:hidden">
              {numbers.aboutDocument}
            </div>
            <TextField
              label={t('core.clients.legal_name')}
              {...text('legalName')}
              error={
                errors.legalName ??
                (tried && !value.legalName.trim() ? t('core.companies.legal_name_missing') : undefined)
              }
            />
            <TextField label={t('core.companies.name')} hint={t('core.companies.name_help')} {...text('name')} />
            <SelectField
              label={t('core.clients.country')}
              name="country"
              value={value.country}
              error={errors.country}
              onChange={(event) => {
                numbers.forget();
                draft.set({ country: event.target.value });
              }}
            >
              <option value="">{t('core.clients.no_country')}</option>
              {options.map(({ code, name }) => (
                <option key={code} value={code}>
                  {name}
                </option>
              ))}
            </SelectField>
            <fieldset className="space-y-3 text-start">
              <legend className="text-sm font-medium">{t('core.companies.records')}</legend>
              <p className={`text-xs ${MUTED}`}>{t('core.companies.records_help')}</p>
              {value.records.map((one, at) => (
                // They have no ID, and only the last place grows.
                // eslint-disable-next-line react/no-array-index-key
                <div key={at} className="space-y-1.5">
                  <div className="flex items-start gap-2">
                    <div className="grid min-w-0 flex-1 gap-2 sm:grid-cols-2">
                      <TextField
                        label={t('core.companies.record_name')}
                        autoComplete="off"
                        maxLength={80}
                        value={one.name}
                        onChange={(event) => register(at, { name: event.target.value })}
                      />
                      <TextField
                        label={t('core.companies.record_number')}
                        dir="ltr"
                        autoComplete="off"
                        maxLength={40}
                        value={one.number}
                        onChange={(event) => register(at, { number: event.target.value })}
                      />
                    </div>
                    <span className="mt-6">
                      <IconButton
                        label={t('core.companies.record_remove', {
                          name: one.name || String(at + 1),
                        })}
                        onClick={() => draft.set({ records: value.records.filter((_, i) => i !== at) })}
                      >
                        <IconTrash />
                      </IconButton>
                    </span>
                  </div>
                  {errors[`records.${at}`] && (
                    <p role="alert" className="text-xs text-[var(--status-danger)]">
                      {errors[`records.${at}`]}
                    </p>
                  )}
                </div>
              ))}
              {value.records.length < maxRecords && (
                <button
                  type="button"
                  className={LINK_BUTTON}
                  onClick={() => draft.set({ records: [...value.records, { name: '', number: '' }] })}
                >
                  {t('core.companies.record_add')}
                </button>
              )}
            </fieldset>
          </Row>
          <Row title={t('core.clients.address')} about={t('core.companies.address_help')}>
            {postal ? (
              numbered('postalCode')
            ) : (
              <TextField label={t('core.clients.postal_code')} {...text('postalCode', 40)} />
            )}
            <p role="status" className="text-sm empty:hidden">
              {numbers.aboutPostalCode}
            </p>
            <TextField label={t('core.clients.street')} {...text('street')} />
            <div className="grid items-start gap-4 sm:grid-cols-2">
              <TextField label={t('core.clients.number')} {...text('number')} />
              <TextField label={t('core.clients.extra')} {...text('extra')} />
              <TextField
                label={t('core.clients.district')}
                {...text('district')}
                hint={pack ? undefined : t('core.clients.district_help')}
              />
              <TextField label={t('core.clients.city')} {...text('city')} />
              <RegionField pack={pack} {...text('region')} />
            </div>
          </Row>
          <Row title={t('core.companies.contact')} about={t('core.companies.contact_help')}>
            <div className="grid items-start gap-4 sm:grid-cols-2">
              <TextField label={t('core.clients.email')} type="email" dir="ltr" {...text('email', 254)} />
              <TextField label={t('core.clients.phone')} type="tel" dir="ltr" {...text('phone', 40)} />
            </div>
          </Row>
          {company && (
            <Row title={t('core.companies.signers')} about={t('core.companies.signers_help')}>
              {company.signers.length > 0 ? (
                <ul className="divide-y divide-[var(--border-subtle)]">
                  {company.signers.map((one) => (
                    <SignerLine key={one.id} signer={one} onEdit={() => setSigning({ signer: one })} />
                  ))}
                </ul>
              ) : (
                <p className={`text-sm ${MUTED}`}>{t('core.companies.no_signers')}</p>
              )}
              <Button onClick={() => setSigning({})}>{t('core.companies.add_signer')}</Button>
            </Row>
          )}
          {company && (
            <Row
              title={t('core.companies.uses')}
              about={
                <>
                  <p>{t('core.companies.uses_help')}</p>
                  {missing > 0 && (
                    <p className="mt-2">
                      <Lacking>{t('core.companies.missing', { count: missing })}</Lacking>
                    </p>
                  )}
                </>
              }
            >
              {people.map((person) => (
                <section key={person} className="space-y-2">
                  {people.length > 2 && person && (
                    <h4 className="text-sm font-medium break-words">
                      <bdi>{company.signers.find(({ id }) => id === person)?.name}</bdi>
                    </h4>
                  )}
                  <dl className="divide-y divide-[var(--border-subtle)] text-sm">
                    {uses
                      .filter(({ signer }) => signer === person)
                      .map((use) => {
                        const name = nameOfUse(use, savedPack);

                        return (
                          <div key={use.name} className="grid gap-x-4 py-2 sm:grid-cols-[13rem_minmax(0,1fr)]">
                            <dt className={MUTED}>{name}</dt>
                            <dd className="min-w-0 break-words tabular-nums">
                              {use.value ? (
                                <bdi>{use.value}</bdi>
                              ) : (
                                <span className="flex flex-wrap items-center gap-3">
                                  {use.optional ? (
                                    <span className={MUTED}>{t('core.companies.not_informed')}</span>
                                  ) : (
                                    <Lacking>{t('core.companies.lacking')}</Lacking>
                                  )}
                                  <button
                                    type="button"
                                    className={LINK_BUTTON}
                                    aria-label={t('core.companies.fill_named', {
                                      name,
                                    })}
                                    onClick={() => fillIn(use)}
                                  >
                                    {t('core.companies.fill')}
                                  </button>
                                </span>
                              )}
                            </dd>
                          </div>
                        );
                      })}
                  </dl>
                </section>
              ))}
              <p className={`text-xs ${MUTED}`}>{t('core.companies.uses_note')}</p>
            </Row>
          )}
          {company && listed && (
            <Row
              title={t('core.companies.situation')}
              about={t(company.default ? 'core.companies.default_help' : 'core.companies.archive_help')}
            >
              {company.default ? (
                <p className={`text-sm ${MUTED}`}>{t('core.companies.archive_default')}</p>
              ) : company.archived ? (
                <Button disabled={busy} onClick={() => router.delete(`${path}/archive`, wait)}>
                  {t('core.companies.restore')}
                </Button>
              ) : (
                <div className="flex flex-wrap gap-2">
                  <Button disabled={busy} onClick={() => setAsking('default')}>
                    {t('core.companies.make_default')}
                  </Button>
                  <Button disabled={busy} onClick={() => setAsking('archive')}>
                    {t('core.companies.archive')}
                  </Button>
                </div>
              )}
            </Row>
          )}
        </Rows>
      </div>
      {!company && <p className={`text-start text-sm ${MUTED}`}>{t('core.companies.signers_later')}</p>}
      <SaveBar
        dirty={draft.dirty || !company}
        busy={busy}
        create={company ? undefined : t('core.companies.create')}
        onSave={save}
        onCancel={() => {
          numbers.forget();
          setTried(false);
          draft.reset();
          if (!company && listed) router.get(COMPANIES);
        }}
      />
      {company && signing && (
        <SignerDrawer
          company={company.id}
          signer={signing.signer}
          first={company.signers.length === 0}
          focus={signing.focus}
          pack={savedPack}
          team={team}
          onClose={() => setSigning(undefined)}
        />
      )}
      {company && asking && (
        <ConfirmDialog
          title={t(asking === 'default' ? 'core.companies.default_question' : 'core.companies.archive_question')}
          confirmLabel={t(asking === 'default' ? 'core.companies.make_default' : 'core.companies.archive')}
          onConfirm={() => router.post(`${path}/${asking}`, {}, wait)}
          onClose={() => setAsking(undefined)}
          tone="primary"
        >
          <p className="text-sm">
            {t(asking === 'default' ? 'core.companies.default_confirm' : 'core.companies.archive_confirm', {
              name: company.name,
            })}
          </p>
        </ConfirmDialog>
      )}
    </SettingsLayout>
  );
}

function SignerLine({ signer, onEdit }: { signer: Signer; onEdit: () => void }) {
  const about = [
    signer.gone
      ? t('core.companies.account_gone')
      : signer.member
        ? t('core.companies.with_account')
        : t('core.companies.without_account'),
    signer.until && !signer.expired && t('core.companies.signs_until', { date: formatDate(signer.until) }),
  ].filter(Boolean);

  return (
    <li className="flex items-start justify-between gap-3 py-3 first:pt-0">
      <div className="min-w-0 space-y-1 text-start">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
          <bdi className="min-w-0 break-words">{signer.name}</bdi>
          {signer.signs && !signer.expired && <Tag name={t('core.companies.signs_tag')} />}
          {signer.expired && <Lacking>{t('core.companies.expired', { date: formatDate(signer.until) })}</Lacking>}
        </p>
        {(signer.position || signer.email) && (
          <p className={`text-xs break-words ${MUTED}`}>
            {[signer.position, signer.email].filter(Boolean).join(' · ')}
          </p>
        )}
        <p className={`text-xs ${MUTED}`}>{about.join(' ')}</p>
      </div>
      <Button variant="ghost" aria-label={t('core.companies.edit_named', { name: signer.name })} onClick={onEdit}>
        {t('core.clients.edit_action')}
      </Button>
    </li>
  );
}
