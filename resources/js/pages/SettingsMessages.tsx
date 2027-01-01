import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { IconChevronRight, IconLock, Switch, formatList, moduleText, t } from '../../../web/ui-kit';
import { CARD, MUTED } from '../records/look';
import { SettingsLayout } from '../settings/SectionLayout';
import { MESSAGES, nameOf, type MessageTemplate } from '../settings/messages';

const GROUPS = [
  { name: 'work', help: 'core.messages.group_work_help' },
  { name: 'reminders', help: undefined },
  { name: 'clients', help: 'core.messages.group_clients_help' },
  { name: 'signing', help: 'core.messages.group_signing_help' },
  { name: 'paying', help: 'core.messages.group_paying_help' },
  { name: 'access', help: 'core.messages.group_access_help' },
] as const;

/** The e-mails that the system sends, and which ones the agency uses. */
export default function SettingsMessages({ templates, locales }: { templates: MessageTemplate[]; locales: string[] }) {
  const [busy, setBusy] = useState('');
  const turn = (id: string, on: boolean) =>
    router.put(
      `${MESSAGES}/${id}/enabled`,
      { on, list: true },
      { preserveScroll: true, onStart: () => setBusy(id), onFinish: () => setBusy('') },
    );
  const line = ({ on, changed }: MessageTemplate) =>
    [
      !on && t('core.messages.nobody'),
      changed.length > 0 &&
        t('core.messages.changed', { languages: formatList(changed.map((one) => nameOf(one, locales))) }),
    ]
      .filter(Boolean)
      .join(' · ');

  return (
    <SettingsLayout help={t('core.messages.help')}>
      {GROUPS.map(({ name, help }) => (
        <section key={name} aria-label={t(`core.messages.group_${name}`)} className="space-y-2 text-start">
          <h3 className={`text-xs font-medium ${MUTED}`}>{t(`core.messages.group_${name}`)}</h3>
          <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
            {templates
              .filter((one) => one.group === name)
              .map((one) => (
                <li
                  key={one.id}
                  className="relative flex items-center gap-2 py-3 ps-4 pe-2 hover:bg-[var(--surface-subtle)]"
                >
                  <div className="min-w-0 flex-1 text-sm">
                    <Link
                      href={`${MESSAGES}/${one.id}`}
                      className="font-medium after:absolute after:inset-0 focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-[var(--accent-solid)]"
                    >
                      {moduleText(`core.messages.${one.id}`)}
                    </Link>
                    <p className={`break-words ${MUTED}`}>{moduleText(`core.messages.${one.id}_about`)}</p>
                    {line(one) && <p className={`mt-0.5 text-xs ${MUTED}`}>{line(one)}</p>}
                  </div>
                  {one.fixed ? (
                    <span className={`flex w-11 shrink-0 justify-center ${MUTED}`}>
                      <IconLock className="size-4" />
                      <span className="sr-only">{t('core.messages.always')}</span>
                    </span>
                  ) : (
                    <Switch
                      on={one.on}
                      label={moduleText(`core.messages.${one.id}`)}
                      disabled={busy === one.id}
                      onChange={(on) => turn(one.id, on)}
                    />
                  )}
                  <IconChevronRight className={`size-4 shrink-0 rtl:-scale-x-100 max-md:hidden ${MUTED}`} />
                </li>
              ))}
          </ul>
          {help && <p className={`text-xs ${MUTED}`}>{t(help)}</p>}
        </section>
      ))}
    </SettingsLayout>
  );
}
