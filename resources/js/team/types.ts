import type { Money } from '../../../web/ui-kit';
import type { ClientTab } from '../clients/types';
import type { DataScope } from '../components/DataScopeField';

/** What the agency knows about someone of its team: staff.Profile. */
export interface StaffProfile {
  jobTitle: string;
  phone: string;
  links: string[];
  signature: string;
  /** The address of the image, or empty. */
  photo: string;
}

export interface Member extends StaffProfile {
  id: string;
  name: string;
  email: string;
  roleId: string;
  role: string;
  dataScope: DataScope;
  suspended: boolean;
  hasSecondFactor: boolean;
  self: boolean;
  /** False for oneself, and for whoever has a role that allows more. */
  manageable: boolean;
  joinedAt: string;
  /** Null for whoever never came. */
  seenAt: string | null;
}

/** The working week and the value of the hour: hours.Profile. */
export interface Terms {
  /** In minutes. */
  week: number;
  /** Absent for whoever does not see values. */
  rate?: Money;
  /** The billable time that follows the value of the person, and how much of it has none yet. */
  logged: number;
  blank: number;
}

/** How long each field may be. */
export interface Limits {
  jobTitle: number;
  phone: number;
  links: number;
  signature: number;
}

export type MemberTab = ClientTab;

export interface Choice {
  id: string;
  name: string;
  dataScope: DataScope;
  owner: boolean;
}

/** What a role allows about one thing. */
export interface Allowed {
  name: string;
  allows: string[];
}
