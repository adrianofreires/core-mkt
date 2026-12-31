import { usePage } from '@inertiajs/react';
import { IconDownload, formatDateTime, t } from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { CARD, H2, LINK, MUTED } from '../look';
import { logText, whereAndWhen, type Happened, type Version } from './signing';

export const ROW = 'flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3';

export function Download({ href, label }: { href: string; label: string }) {
  return (
    <a href={href} download aria-label={label} className={`inline-flex min-h-10 items-center gap-2 ${LINK}`}>
      <IconDownload className="size-4" />
      {t('core.signing.download')}
    </a>
  );
}

/** The texts that somebody closed, with what happened to each one. Those that nobody had signed stay here too. */
export function Versions({ list, home }: { list: Version[]; home: string }) {
  return list.map((version) => (
    <details key={version.number} className={`${CARD} p-5 text-sm`}>
      <summary className="cursor-pointer rounded focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]">
        <span className={H2}>{t('core.signing.version_log', { number: version.number })}</span>{' '}
        {!version.current && <span className={MUTED}>{t('core.signing.old_mark')}</span>}
      </summary>
      {!version.current && <p className={`mt-2 text-xs ${MUTED}`}>{t('core.signing.old_about')}</p>}
      <Log version={version} />
      <Download href={`${home}/${version.number}/pdf`} label={t('core.signing.final', { number: version.number })} />
    </details>
  ));
}

function Log({ version }: { version: Version }) {
  const first = t('core.signing.log_prepared', { by: version.by ?? '', number: version.number });

  return (
    <ul className="divide-y divide-[var(--border-subtle)]">
      {[...version.log].reverse().map((one, at) => (
        <Line key={version.log.length - at} at={one.at} text={logText(one)} more={one} />
      ))}
      <Line at={version.at} text={first} />
    </ul>
  );
}

function Line({ at, text, more }: { at: string; text: string; more?: Happened }) {
  const { user } = usePage<SharedProps>().props;

  return (
    <li className={ROW}>
      <div className="min-w-0 flex-1 basis-52 break-words">
        <p>{text}</p>
        {more?.kind === 'signed' && <p className={`text-xs tabular-nums ${MUTED}`}>{whereAndWhen(more)}</p>}
        {more?.why && <p className={`text-xs whitespace-pre-line ${MUTED}`}>{more.why}</p>}
      </div>
      <time dateTime={at} className={`text-xs tabular-nums ${MUTED}`}>
        {formatDateTime(at, user.timeZone)}
      </time>
    </li>
  );
}
