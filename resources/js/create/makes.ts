import type { ModuleIconName } from '../../../web/ui-kit';

/** A kind of record of a module that the person may create: records.Make. */
export interface Make {
  path: string;
  label: string;
  icon: ModuleIconName;
  /** A drawer over the list, or over the tab of a client, creates it. */
  inline: boolean;
  ofClient: boolean;
}

/** The client whose page is open. */
export interface Here {
  id: string;
  name: string;
}

/** The address of the form of a new record. On the page of a client, it begins with that client. */
export function addressOf({ path, inline, ofClient }: Make, client?: Here): string {
  if (!client || !ofClient) return inline ? `${path}?new=1` : `${path}/new`;

  return inline ? `/app/clients/${client.id}/${path.replace('/app/', '')}?new=1` : `${path}/new?client=${client.id}`;
}
