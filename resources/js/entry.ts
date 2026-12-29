import { usePage } from '@inertiajs/react';

/** Whether an address is of the portal of the clients: middleware.PortalEntry. */
export const inPortal = (path: string) => /^\/(auth\/)?portal(\/|$|\?)/.test(path);

const TEAM = { portal: false, base: '/auth/agency', twoFactor: '/app/two-factor', identity: '/app/identity' };
const PORTAL = { portal: true, base: '/auth/portal', twoFactor: '/portal/two-factor', identity: '/portal/identity' };

/** The addresses to get in, which the team and the contacts of the clients have each on their own. */
export function useEntry() {
  return inPortal(usePage().url) ? PORTAL : TEAM;
}
