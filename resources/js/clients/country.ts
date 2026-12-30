import type { Format } from '../../../web/ui-kit';
import type { Address, Client } from './types';

// What a Country Pack adds to the form of a client: handlers/clients/country.go.

export interface LegalDocument extends Format {
  of: Client['kind'];
}

export interface Pack {
  /** The country, as in ISO 3166-1. */
  code: string;
  documents: LegalDocument[] | null;
  postalCode: Format | null;
  regions: string[] | null;
  /** The kinds of number that people may look up. */
  lookups: string[];
  /** The key of the name of another number that identifies a person, or empty. */
  identityCard: string;
}

/** What the form of a client and an answer have in common. */
export type Details = Record<'name' | 'legalName' | 'email' | 'phone' | keyof Address, string>;
export type Detail = keyof Details;

/** What a service outside knows of a number: sdk.Finding. Status and warning are keys of texts of the module. */
export interface Finding extends Details {
  status: string;
  warning: string;
  /** The civil date of the data, or empty. */
  day: string;
}

export interface Answer {
  result: 'found' | 'missing' | 'down' | 'busy';
  found: Finding;
}

export const PLACE = ['postalCode', 'street', 'number', 'extra', 'district', 'city', 'region'] as const;
const CONTACT = ['email', 'phone'] as const;
const ALL: Detail[] = ['name', 'legalName', ...CONTACT, ...PLACE];

export const isPlace = (name: Detail) => (PLACE as readonly string[]).includes(name);
/** A company often registers those of its accountant. */
export const isContact = (name: Detail) => (CONTACT as readonly string[]).includes(name);

/** The last part of the key of a format, such as cnpj. */
export const kindOf = (format: Format) => format.label.slice(format.label.lastIndexOf('.') + 1);

/**
 * Takes from an answer only what is still empty in the form. An address goes whole or not at all, because half of one and
 * half of another is nowhere, and nobody gets an e-mail or a phone that may be of someone else.
 */
export function fill(found: Finding, now: Details): Partial<Details> {
  const placed = PLACE.some((name) => now[name]);

  return Object.fromEntries(
    ALL.filter((name) => found[name] && !now[name] && !isContact(name) && !(placed && isPlace(name))).map((name) => [
      name,
      found[name],
    ]),
  );
}

/** What the answer has that the form does not, for the person to choose. */
export const others = (found: Finding, now: Details): Detail[] =>
  ALL.filter((name) => found[name] && found[name] !== now[name]);

/** What an address by postal code changes. That of a whole city has no street, and the number is never in it. */
export const placeOf = (found: Finding): Partial<Details> => ({
  city: found.city,
  region: found.region,
  ...(found.street && { street: found.street, district: found.district }),
});

export async function ask(country: string, kind: string, number: string): Promise<Answer> {
  const nothing = { result: 'down', found: {} as Finding } as const;
  try {
    const response = await fetch('/app/lookups', {
      method: 'POST',
      headers: { 'content-type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ country, kind, number }),
    });

    return response.ok ? ((await response.json()) as Answer) : nothing;
  } catch {
    return nothing;
  }
}
