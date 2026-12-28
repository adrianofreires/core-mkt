import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { t, type MessageKey } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, MUTED } from '../records/look';
import { AccountLayout } from '../settings/SectionLayout';
import { showTheme, type Theme } from '../theme';

const THEMES: { theme: Theme; name: MessageKey; about: MessageKey }[] = [
  { theme: 'light', name: 'core.appearance.light', about: 'core.appearance.light_about' },
  { theme: 'dark', name: 'core.appearance.dark', about: 'core.appearance.dark_about' },
  { theme: 'system', name: 'core.appearance.system', about: 'core.appearance.system_about' },
];

export default function Appearance() {
  const saved = usePage<SharedProps>().props.user.theme;
  const [chosen, setChosen] = useState(saved);
  const choose = (theme: Theme) => {
    setChosen(theme);
    showTheme(theme);
    const undo = () => {
      setChosen(saved);
      showTheme(saved);
    };
    router.put('/app/account/appearance', { theme }, {
      preserveScroll: true,
      preserveState: true,
      onError: undo,
      onHttpException: undo,
      onNetworkError: undo,
    });
  };

  return (
    <AccountLayout>
      <section className={`${CARD} p-5`}>
        <fieldset>
          <legend className="text-sm font-medium">{t('core.appearance.theme')}</legend>
          <p className={`mt-1 mb-4 text-xs ${MUTED}`}>{t('core.appearance.theme_help')}</p>
          <div className="grid gap-3 sm:grid-cols-3">
            {THEMES.map(({ theme, name, about }) => (
              <label
                key={theme}
                className={`cursor-pointer rounded-lg border p-2.5 has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-[var(--accent-solid)] ${
                  chosen === theme
                    ? 'border-[var(--accent-solid)] ring-1 ring-[var(--accent-solid)]'
                    : 'border-[var(--border-strong)] hover:bg-[var(--surface-subtle)]'
                }`}
              >
                <span className="relative block h-24 overflow-hidden rounded-md border border-[var(--border-subtle)]">
                  <Drawing theme={theme === 'dark' ? 'dark' : 'light'} />
                  {theme === 'system' && <Drawing theme="dark" half />}
                </span>
                <span className="mt-2.5 flex items-start gap-2">
                  <input
                    type="radio"
                    name="theme"
                    checked={chosen === theme}
                    onChange={() => choose(theme)}
                    className="mt-0.5 size-4 shrink-0 accent-[var(--accent-solid)] outline-none"
                  />
                  <span>
                    <span className="block text-sm font-medium">{t(name)}</span>
                    <span className={`block text-xs ${MUTED}`}>{t(about)}</span>
                  </span>
                </span>
              </label>
            ))}
          </div>
        </fieldset>
      </section>
    </AccountLayout>
  );
}

const LINE = 'block h-1.5 rounded-sm bg-[var(--border-strong)]';

/** The system in one theme, whatever that of the page. The half goes over the other theme. */
function Drawing({ theme, half = false }: { theme: 'light' | 'dark'; half?: boolean }) {
  return (
    <span
      data-theme={theme}
      aria-hidden="true"
      className={`absolute inset-0 flex bg-[var(--surface-canvas)] ${half ? '[clip-path:polygon(100%_0,100%_100%,0_100%)]' : ''}`}
    >
      <span className="w-1/4 space-y-1.5 border-e border-[var(--border-subtle)] p-2">
        <span className="block size-3 rounded-sm bg-[var(--accent-solid)]" />
        <span className={LINE} />
        <span className={LINE} />
        <span className={LINE} />
      </span>
      <span className="flex-1">
        <span className="flex h-4 items-center border-b border-[var(--border-subtle)] bg-[var(--surface-base)] px-2">
          <span className={`w-1/2 ${LINE}`} />
        </span>
        <span className="m-2 block space-y-1.5 rounded-sm border border-[var(--border-subtle)] bg-[var(--surface-base)] p-2">
          <span className="block h-1.5 w-3/4 rounded-sm bg-[var(--text-primary)]" />
          <span className={LINE} />
          <span className={`w-2/3 ${LINE}`} />
        </span>
      </span>
    </span>
  );
}
