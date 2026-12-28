import { currencyName, currentLocale, countryName, t } from '../../../web/ui-kit';
import { timeIn, zoneOf } from '../settings/zones';

export interface Address {
  street: string;
  number: string;
  extra: string;
  district: string;
  city: string;
  region: string;
  postalCode: string;
}

/** The language, the currency, and the time zone, each one empty when it is that of the agency. */
export interface Ways {
  locale: string;
  currency: string;
  timeZone: string;
}

export interface Client extends Ways {
  id: string;
  kind: 'organization' | 'person';
  name: string;
  legalName: string;
  /** ISO 3166-1, or empty. */
  country: string;
  document: string;
  email: string;
  phone: string;
  website: string;
  address: Address;
  archived: boolean;
  /** The address of the image, or empty. */
  logo: string;
  groups: string[];
  groupNames: string[];
  tags: string[];
  /** An instant. */
  since: string;
}

/** What a Country Pack says of the document of a client: keys of texts. */
export interface Papers {
  label: string;
  /** Only when the number does not check. */
  notice?: string;
}

export interface Contact {
  id: string;
  name: string;
  jobTitle: string;
  email: string;
  phone: string;
  /** Empty when it is that of the client. */
  locale: string;
  tags: string[];
  /** Each client with contacts has one who speaks for it. */
  main: boolean;
  /** The address of the image, or empty. */
  photo: string;
}

/** A part of the page of a client that this person may open: tab of handlers/clients. */
export interface ClientTab {
  /** Its place in the address, and empty for the first one. */
  name: string;
  label: string;
  group: string;
  count?: number;
}

/** A language in the words of whoever reads, such as "inglês". */
export const languageIn = (locale: string) =>
  new Intl.DisplayNames([currentLocale()], { type: 'language' }).of(locale.split('-')[0]) ?? locale;

export const speaks = (locale: string) => t('core.client.speaks', { language: languageIn(locale) });

/** What the team has to remember before it writes or calls: where the client is not as the agency. */
export function apart(client: Ways, agency: Ways): string[] {
  const differs = (name: keyof Ways) => client[name] !== '' && client[name] !== agency[name];

  return [
    differs('locale') && speaks(client.locale),
    differs('currency') && currencyName(client.currency),
    differs('timeZone') &&
      t('core.client.time_there', { time: timeIn(client.timeZone), city: zoneOf(client.timeZone).city }),
  ].filter((text) => text !== false);
}

/** The lines of an address, as on an envelope. */
export function addressLines({ address, country }: Pick<Client, 'address' | 'country'>): string[] {
  const { street, number, extra, district, city, region, postalCode } = address;
  const join = (parts: string[], between: string) => parts.filter(Boolean).join(between);
  const lines = [
    join([street, number, extra], ', '),
    district,
    join([join([city, region], ', '), postalCode], ' '),
  ].filter(Boolean);

  return lines.length > 0 && country ? [...lines, countryName(country)] : lines;
}
