import { formatDate, formatDateTime, formatList, t } from '../../../web/ui-kit';
import type { MailChoice } from '../portal/notices';

export type Area = 'company' | 'brand' | 'projects' | 'approvals' | 'accesses' | 'contracts';

/** What a contact has of the portal: auth.PortalContact. */
export interface PortalAccess {
  contact: string;
  status: 'none' | 'invited' | 'expired' | 'active' | 'suspended';
  /** The address that signs in, which may no longer be that of the contact. */
  email: string;
  areas: Area[];
  until: string | null;
  seen: string | null;
  /** The other clients whose portal the same person enters. */
  others: string[];
  hasSecondFactor: boolean;
}

/** What the tab of the contacts knows of the portal. */
export interface ClientPortal {
  /** By the ID of the contact. Those whom nobody invited are not here. */
  accesses: Partial<Record<string, PortalAccess>>;
  areas: Area[];
  /** Those that the agency shows to its clients. */
  open: Area[];
  invites: boolean;
  previews: boolean;
  /** The person may write the e-mail in the record of the contact. */
  writesEmail: boolean;
  /** How long an invitation works. */
  days: number;
  maxNote: number;
  /** Who answers about what the agency sends to approve, with or without an account (EM-91). */
  answering: {
    /** The IDs of the contacts. */
    contacts: string[];
    /** The choice of the agency about links, and that of this client. */
    allowed: boolean;
    links: boolean;
  };
  /** The person may change the settings of the portal. */
  managesPortal: boolean;
  /** What each contact receives by e-mail, by the ID of the contact (EM-92). */
  receiving: Partial<Record<string, Receives>>;
  /** The server can send e-mail. */
  mails: boolean;
}

export interface Receives {
  email: string;
  suspended: boolean;
  /** They have an account in the portal. */
  account: boolean;
  /** Empty for who hears of nothing. */
  choices: MailChoice[];
}

/** What goes by e-mail to a contact, in one line. */
export function mailsOf(one: Receives, sends: boolean): string {
  if (one.suspended) return t('core.portal_access.mails_suspended');
  if (one.choices.length === 0) return t('core.portal_access.mails_nothing');
  if (!sends) return t('core.portal_access.mails_unavailable');
  if (!one.email) return t('core.portal_access.mails_no_address');
  const kinds = one.choices.filter(({ state, off }) => state === 'on' && !off);

  return kinds.length > 0
    ? t('core.portal_access.mails', { kinds: formatList(kinds.map(({ kind }) => t(`core.heard.kind_${kind}_short`))) })
    : t('core.portal_access.mails_none');
}

export const areaNames = (areas: Area[]) => formatList(areas.map((area) => t(`core.portal_settings.area_${area}`)));

/** The status of a contact in one sentence. */
export function statusOf(access: PortalAccess | undefined, timeZone: string): string {
  switch (access?.status) {
    case 'invited':
      return t('core.portal_access.invited_until', { when: dayOf(access.until!, timeZone) });
    case 'expired':
      return t('core.portal_access.expired');
    case 'active':
      return access.seen
        ? t('core.portal_access.active_seen', { when: formatDateTime(access.seen, timeZone) })
        : t('core.portal_access.active');
    case 'suspended':
      return t('core.portal_access.paused');
    default:
      return t('core.portal_access.none');
  }
}

const dayOf = (at: string, timeZone: string) =>
  formatDate(new Intl.DateTimeFormat('en-CA', { timeZone }).format(new Date(at)));
