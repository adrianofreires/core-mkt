import type { ModuleIconName } from '../../../web/ui-kit';
import type { CustomValue, Field } from '../records/types';

/** A place where a client publishes: channels.Channel. */
export interface Channel {
  id: string;
  name: string;
  /** Empty for a name that the system does not know. */
  icon: ModuleIconName | '';
  url: string;
  about: string;
  /** The client sees it. */
  inPortal: boolean;
  /** A contact wrote it in the portal. */
  fromClient: boolean;
  revision: number;
  custom: CustomValue[];
}

/** One that the form offers. */
export interface Network {
  name: string;
  icon: ModuleIconName | '';
  /** There, @name is enough to find a profile. */
  handles: boolean;
}

export interface EditingChannel {
  /** Null for a new one. */
  channel: Channel | null;
  networks: Network[];
  custom: Field[];
}

/** What crosses to the client. Missing while the server keeps the portal closed. */
export interface ChannelsOut {
  /** The agency shows the data of the company in the portal, where the channels are. */
  open: boolean;
  /** The contacts may write them. */
  fills: boolean;
  previews: boolean;
  /** The person may open the area. */
  settings: boolean;
}

/** An address without what nobody reads. */
export const shortAddress = (url: string) => url.replace(/^https?:\/\/(www\.)?/, '').replace(/\/$/, '');
