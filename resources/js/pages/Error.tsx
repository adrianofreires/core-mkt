import '../../../web/ui-kit/tokens.css';

interface ErrorProps {
  status?: number;
  message?: string;
}

const DEFAULT_MESSAGES: Record<number, string> = {
  403: 'Forbidden',
  404: 'Page Not Found',
  500: 'Server Error',
  503: 'Service Unavailable',
};

export default function Error({ status = 404, message }: ErrorProps) {
  const title = message || DEFAULT_MESSAGES[status] || 'Unexpected Error';

  return (
    <div className="flex min-h-screen items-center justify-center bg-[var(--surface-canvas)] px-6 text-[var(--text-primary)]">
      <main className="flex items-center gap-4 text-[var(--text-secondary)]">
        <span className="border-e border-[var(--border-subtle)] pe-4 font-mono tabular-nums text-lg font-medium text-[var(--text-primary)]">
          {status}
        </span>
        <span className="text-sm">{title}</span>
      </main>
    </div>
  );
}
