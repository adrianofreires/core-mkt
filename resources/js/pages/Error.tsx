import '../../../web/ui-kit/tokens.css';
import { Head } from '@inertiajs/react';
import { t, type MessageKey } from '../../../web/ui-kit';

interface ErrorProps {
  error: { status: number };
}

const MESSAGES: Partial<Record<number, MessageKey>> = {
  403: 'core.error.forbidden',
  404: 'core.error.not_found',
  419: 'core.error.page_expired',
  429: 'core.error.too_many_requests',
  500: 'core.error.server_error',
  503: 'core.error.unavailable',
};

export default function Error({ error }: ErrorProps) {
  const message = t(MESSAGES[error.status] ?? 'core.error.unexpected');

  return (
    <div className="flex min-h-screen items-center justify-center bg-[var(--surface-canvas)] px-6 text-[var(--text-primary)]">
      <Head title={message} />
      <main className="space-y-4 text-center">
        <div className="flex items-center gap-4 text-[var(--text-secondary)]">
          <span className="border-e border-[var(--border-subtle)] pe-4 font-mono tabular-nums text-lg font-medium text-[var(--text-primary)]">
            {error.status}
          </span>
          <h1 className="text-sm">{message}</h1>
        </div>
        <a href="/" className="text-sm text-[var(--accent-text)] underline underline-offset-4">
          {t('core.error.back_home')}
        </a>
      </main>
    </div>
  );
}
