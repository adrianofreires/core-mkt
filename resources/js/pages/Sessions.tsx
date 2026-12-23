import { router, usePage } from '@inertiajs/react';
import { Button, formatDateTime, t } from '../../../web/ui-kit';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

interface Session {
  id: string;
  browser: string;
  system: string;
  ipAddress: string;
  createdAt: string;
  lastActiveAt: string;
  current: boolean;
}

export default function Sessions({ sessions }: { sessions: Session[] }) {
  const { user } = usePage<SharedProps>().props;

  return (
    <AgencyLayout
      title={t('core.nav.sessions')}
      subtitle={t('core.sessions.description')}
      actions={
        sessions.some((session) => !session.current) && (
          <Button onClick={() => router.delete('/app/sessions')}>{t('core.sessions.end_others')}</Button>
        )
      }
    >
      <ul className="max-w-3xl divide-y divide-[var(--border-subtle)] rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)]">
        {sessions.map((session) => {
          const device =
            [session.browser, session.system].filter(Boolean).join(' · ') || t('core.sessions.unknown_device');

          return (
            <li key={session.id} className="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
              <div className="min-w-0 space-y-1 text-start">
                <p className="text-sm font-medium">
                  {device}
                  {session.current && (
                    <span className="ms-2 font-normal text-[var(--text-secondary)]">{t('core.sessions.current')}</span>
                  )}
                </p>
                <p className="text-xs tabular-nums text-[var(--text-secondary)]">
                  <bdi>{session.ipAddress}</bdi>
                  {' · '}
                  {t('core.sessions.last_active', { when: formatDateTime(session.lastActiveAt, user.timeZone) })}
                  {' · '}
                  {t('core.sessions.signed_in', { when: formatDateTime(session.createdAt, user.timeZone) })}
                </p>
              </div>
              {!session.current && (
                <Button
                  aria-label={t('core.sessions.end_named', { device })}
                  onClick={() => router.delete(`/app/sessions/${session.id}`, { preserveScroll: true })}
                >
                  {t('core.sessions.end')}
                </Button>
              )}
            </li>
          );
        })}
      </ul>
    </AgencyLayout>
  );
}
