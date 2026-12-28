import type { router as Router } from '@inertiajs/react';

/** How a person sees the system: auth.Themes. */
export type Theme = 'light' | 'dark' | 'system';

const root = document.documentElement;
const device = matchMedia('(prefers-color-scheme: dark)');
let chosen = (root.dataset.appearance ?? 'light') as Theme;

/** Paints the page. The server does the same before the page has any code (resources/views/app.html). */
export function showTheme(theme: Theme) {
  chosen = theme;
  root.dataset.theme = theme === 'dark' || (theme === 'system' && device.matches) ? 'dark' : 'light';
}

/** Follows the device while the person wants that, and whoever signs in or out. */
export function followPages(router: typeof Router) {
  device.addEventListener('change', () => showTheme(chosen));
  router.on('beforeUpdate', ({ detail: { page } }) => {
    const user = page.props.user as { theme: Theme } | undefined;
    if (user) showTheme(user.theme);
    else if (page.component !== 'Error') showTheme('light');
  });
}
