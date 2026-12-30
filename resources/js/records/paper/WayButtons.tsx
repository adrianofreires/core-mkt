import { t } from '../../../../web/ui-kit';
import { MUTED } from '../look';

export type Way = 'write' | 'preview';

/** Whether the person writes the text or sees it with its values. */
export function WayButtons({ way, onChange }: { way: Way; onChange: (way: Way) => void }) {
  return (
    <div
      role="group"
      aria-label={t('core.paper.way')}
      className="inline-flex rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] p-0.5"
    >
      {(['write', 'preview'] as const).map((id) => (
        <button
          key={id}
          type="button"
          aria-pressed={way === id}
          onClick={() => onChange(id)}
          className={`min-h-8 rounded px-3 text-sm focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10 ${way === id ? 'bg-[var(--surface-subtle)] font-medium' : MUTED}`}
        >
          {t(id === 'write' ? 'core.paper.write' : 'core.paper.preview')}
        </button>
      ))}
    </div>
  );
}
