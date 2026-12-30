import type { ReactNode } from 'react';
import { currentLocale, countryName, moduleText, t } from '../../../web/ui-kit';
import type { Pack } from '../clients/country';
import type { Address } from '../clients/types';

// The companies of the agency: handlers/settings/companies.go.

export const COMPANIES = '/app/settings/companies';

/** Another registration of a company, such as one in its city. */
export interface Registration {
  name: string;
  number: string;
}

/** companies.Details. */
export interface CompanyDetails extends Address {
  /** The trade name, by which the team knows it. */
  name: string;
  legalName: string;
  country: string;
  document: string;
  records: Registration[];
  email: string;
  phone: string;
}

/** companies.SignerDetails. */
export interface SignerDetails {
  /** The membership of who has an account, or empty. */
  member: string;
  name: string;
  position: string;
  email: string;
  signs: boolean;
  /** The last civil date on which they may sign, or empty. */
  until: string;
  document: string;
  identityCard: string;
  identityIssuer: string;
  nationality: string;
  maritalStatus: string;
  profession: string;
  address: string;
}

export interface Signer extends SignerDetails {
  id: string;
  expired: boolean;
  gone: boolean;
}

export interface Company extends CompanyDetails {
  id: string;
  default: boolean;
  archived: boolean;
  signers: Signer[];
}

export interface Colleague {
  id: string;
  name: string;
  email: string;
}

/** Something that the text of a contract may have: companies.Use. */
export interface Use {
  name: string;
  value: string;
  /** The ID of whom it is about, or empty for the company. */
  signer: string;
  optional: boolean;
}

/** The part of a company that its form changes. */
export const detailsOf = (company: Company): CompanyDetails => {
  const { id: _, default: _default, archived: _archived, signers: _signers, ...details } = company;

  return details;
};

const COMPANY_FIELDS: Record<string, keyof CompanyDetails> = {
  legal_name: 'legalName',
  name: 'name',
  document: 'document',
  address: 'street',
  email: 'email',
};

const SIGNER_FIELDS: Record<string, keyof SignerDetails> = {
  signer: 'name',
  position: 'position',
  signer_document: 'document',
  identity_card: 'identityCard',
  nationality: 'nationality',
  marital_status: 'maritalStatus',
  profession: 'profession',
  home: 'address',
};

/** The field that fills in something that a contract uses: of the company, or of who signs for it. */
export function fieldOf({ name }: Use): { company: keyof CompanyDetails } | { signer: keyof SignerDetails } {
  return name in COMPANY_FIELDS ? { company: COMPANY_FIELDS[name] } : { signer: SIGNER_FIELDS[name] };
}

const documentOf = (pack: Pack | undefined, of: 'organization' | 'person') =>
  pack?.documents?.find((one) => one.of === of);

export const companyDocument = (pack?: Pack) => documentOf(pack, 'organization');
export const personDocument = (pack?: Pack) => documentOf(pack, 'person');

export function nameOfUse(use: Use, pack?: Pack): string {
  const person = personDocument(pack);
  const company = companyDocument(pack);
  switch (use.name) {
    case 'legal_name':
      return t('core.clients.legal_name');
    case 'name':
      return t('core.companies.name');
    case 'document':
      return company ? moduleText(company.label) : t('core.clients.document');
    case 'address':
      return t('core.clients.address');
    case 'email':
      return t('core.clients.email');
    case 'signer':
      return t('core.companies.signer');
    case 'position':
      return t('core.companies.use_position');
    case 'signer_document':
      return t('core.companies.of_signer', {
        name: person ? moduleText(person.label) : t('core.companies.person_document'),
      });
    case 'identity_card':
      return t('core.companies.of_signer', { name: moduleText(pack?.identityCard ?? '') });
    case 'nationality':
      return t('core.companies.nationality');
    case 'marital_status':
      return t('core.companies.marital_status');
    case 'profession':
      return t('core.companies.profession');
    default:
      return t('core.companies.use_home');
  }
}

/** The countries by their names. */
export const sortedCountries = (codes: string[]) =>
  codes
    .map((code) => ({ code, name: countryName(code) }))
    .toSorted((a, b) => a.name.localeCompare(b.name, currentLocale()));

/** Something that asks for attention, in one or two words. */
export function Lacking({ children }: { children: ReactNode }) {
  return (
    <span className="inline-block rounded-md bg-[var(--status-warning-soft)] px-1.5 py-0.5 text-xs font-medium text-[var(--status-warning)]">
      {children}
    </span>
  );
}
