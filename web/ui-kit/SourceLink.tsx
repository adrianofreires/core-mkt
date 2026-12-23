import { t } from './i18n';

export interface SourceLinkProps {
  version: string;
  url: string;
}

/** The version in use and its source code, which the AGPL makes available to everyone who uses it. */
export function SourceLink({ version, url }: SourceLinkProps) {
  return (
    <p className="text-xs text-[var(--text-tertiary)]">
      Core MKT <span className="font-mono">{version}</span>
      {' · '}
      <a
        href={url}
        target="_blank"
        rel="noreferrer"
        className="whitespace-nowrap underline underline-offset-4 hover:text-[var(--text-primary)]"
      >
        {t('core.shell.source_code')}
      </a>
    </p>
  );
}
