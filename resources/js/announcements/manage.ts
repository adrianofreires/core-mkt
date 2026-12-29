import { formatDate, formatList, formatMoment, t } from '../../../web/ui-kit';
import type { CustomValue } from '../records/types';

/** Whom one is for on one side: announcements.For. */
export interface For {
  by: 'all' | 'roles' | 'people' | 'groups' | 'clients';
  ids: string[] | null;
}

export type State = 'on' | 'next' | 'draft' | 'over';

/** An announcement for whoever takes care of them: announcements.Row. */
export interface Row {
  id: string;
  title: string;
  html: string;
  state: State;
  team: For | null;
  clients: For | null;
  /** A moment on the clock of the agency, or empty for a draft without one. */
  from: string;
  /** The last day, or empty. */
  until: string;
  ended: string;
  loud: boolean;
  confirms: boolean;
  byMail: boolean;
  revision: number;
  confirmed: number;
  reached: number;
  custom: CustomValue[];
}

export interface Choice {
  id: string;
  name: string;
  role?: string;
  groups?: string[];
  contacts?: number;
}

export interface Choices {
  roles: Choice[];
  people: Choice[];
  /** Why the person may not write to the clients, or empty. */
  toClients: '' | 'off' | 'scope';
  groups: Choice[];
  clients: Choice[];
  now: string;
  usual: string;
}

const namesOf = (list: Choice[], ids: string[] | null) => {
  const names = list.filter(({ id }) => ids?.includes(id)).map(({ name }) => name);
  const gone = (ids?.length ?? 0) - names.length;

  return formatList(gone > 0 ? [...names, t('core.announcements.gone', { count: gone })] : names);
};

/** Whom an announcement is for, in words. */
export function whom({ team, clients }: Pick<Row, 'team' | 'clients'>, all: Choices): string {
  const sides = [
    team &&
      (team.by === 'all'
        ? t('core.announcements.whole_team')
        : t('core.announcements.team_of', { names: namesOf(team.by === 'roles' ? all.roles : all.people, team.ids) })),
    clients &&
      (clients.by === 'all'
        ? t('core.announcements.all_clients')
        : t('core.announcements.clients_of', {
            names: namesOf(clients.by === 'groups' ? all.groups : all.clients, clients.ids),
          })),
  ].filter(Boolean);

  return sides.join(' · ') || t('core.announcements.nobody_chosen');
}

/** Whom it would reach now. The server decides again. */
export function reach({ team, clients }: Pick<Row, 'team' | 'clients'>, all: Choices) {
  const has = (to: For, id = '', kinds: (string | undefined)[] = []) =>
    to.by === 'all' || !!to.ids?.includes(id) || kinds.some((kind) => !!kind && !!to.ids?.includes(kind));
  const people = team ? all.people.filter(({ id, role }) => has(team, id, [role])) : [];
  const firms = clients && !all.toClients ? all.clients.filter(({ id, groups }) => has(clients, id, groups)) : [];

  return {
    people: people.length,
    clients: firms.filter(({ contacts }) => !!contacts),
    contacts: firms.reduce((sum, { contacts = 0 }) => sum + contacts, 0),
  };
}

/** Its days, in words. */
export function when({ state, from, until, ended, loud }: Row): string {
  const parts = [
    from && state === 'next' && t('core.announcements.starts', { when: formatMoment(from) }),
    from && (state === 'on' || state === 'over') && t('core.announcements.since', { when: formatMoment(from) }),
    ended
      ? t('core.announcements.ended_at', { when: formatMoment(ended) })
      : until
        ? t('core.announcements.until', { date: formatDate(until) })
        : t('core.announcements.no_end'),
    loud && t('core.announcements.stands_out'),
  ];

  return parts.filter(Boolean).join(' · ');
}
