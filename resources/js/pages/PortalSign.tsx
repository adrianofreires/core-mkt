import { Link, usePage } from '@inertiajs/react';
import { formatDate, t } from '../../../web/ui-kit';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { PORTAL_H1 } from '../portal/look';
import { Reading, readFirst, type SignLink } from '../portal/Reading';
import { BACK } from '../portal/works';
import { useFresh } from '../records/fresh';
import { MUTED } from '../records/look';

interface PortalSignProps {
  link: SignLink;
  /** Its own address, and that of the record. */
  path: string;
  back: string;
  minutes: number;
  max: number;
}

/** A document that waits for the signature of whoever is signed in to the portal (EM-113). */
export default function PortalSign({ link, path, back, minutes, max }: PortalSignProps) {
  const { portal } = usePage<PortalProps>().props;
  const { paper, state } = link;
  const gone = state === 'old' || state === 'late' || state === 'done' ? state : undefined;
  useFresh(['link']);

  return (
    <PortalLayout>
      <div className="mx-auto max-w-3xl space-y-6">
        <div>
          <Link href={back} className={BACK}>
            {t('core.sign.back')}
          </Link>
          <h1 className={PORTAL_H1}>
            <bdi>{gone || !paper ? t(`core.sign.gone_${gone ?? 'old'}`) : paper.title}</bdi>
          </h1>
          {!gone && <p className={`mt-2 text-sm break-words ${MUTED}`}>{readFirst(link, true)}</p>}
        </div>
        {gone && (
          <p className="text-sm">
            {t(`core.sign.gone_${gone}_help`, { date: link.until ? formatDate(link.until) : '' })}
          </p>
        )}
        {portal.preview && !gone && <p className={`text-sm ${MUTED}`}>{t('core.sign.preview')}</p>}
        {!gone && paper && (
          <Reading path={path} link={link} paper={paper} minutes={minutes} max={max} portal looking={portal.preview} />
        )}
      </div>
    </PortalLayout>
  );
}
