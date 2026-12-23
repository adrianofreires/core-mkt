import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, t } from '../../../web/ui-kit';
import { EntryLayout } from '../layouts/EntryLayout';

export default function RecoveryCodes({ codes, next }: { codes: string[]; next: string }) {
  const [copied, setCopied] = useState(false);

  return (
    <EntryLayout title={t('core.two_factor.recovery_codes')}>
      <p className="text-sm text-[var(--text-secondary)]">{t('core.two_factor.recovery_help')}</p>
      <ul
        dir="ltr"
        className="space-y-1 rounded-md bg-[var(--surface-subtle)] px-4 py-3 text-center font-mono text-sm tabular-nums"
      >
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <div className="space-y-2">
        {/* Browsers offer the clipboard only over HTTPS or on this computer. */}
        {window.isSecureContext && (
          <Button
            className="w-full"
            onClick={() => void navigator.clipboard.writeText(codes.join('\n')).then(() => setCopied(true))}
          >
            {copied ? t('core.two_factor.copied') : t('core.two_factor.copy')}
          </Button>
        )}
        <Button variant="primary" className="w-full" onClick={() => router.visit(next, { replace: true })}>
          {t('core.two_factor.codes_saved')}
        </Button>
      </div>
    </EntryLayout>
  );
}
