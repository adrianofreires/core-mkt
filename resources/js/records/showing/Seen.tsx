import { IconEye, t } from '../../../../web/ui-kit';

/** The only mark of what crosses to the client. What is internal has none. */
export const Seen = () => (
  <span className="inline-flex w-fit items-center gap-1.5 rounded-md bg-[var(--status-portal-soft)] px-1.5 py-0.5 text-xs font-medium text-[var(--status-portal)]">
    <IconEye className="size-3.5 shrink-0" />
    {t('core.showing.seen')}
  </span>
);
