import { Link } from '@inertiajs/react';
import { t } from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { PRIMARY_LINK } from '../records/look';
import { Sheets } from '../records/paper/Sheets';
import { TO_SIGN } from '../records/signing/signing';
import type { SignLink } from '../portal/Reading';

/** A document, whole, for who signs it for the agency. Opening it is what lets them sign. */
export default function ToSignOne({ link }: { link: SignLink }) {
  const { paper } = link;
  const as = link.for
    ? t(link.job ? 'core.sign.for_as' : 'core.sign.for', { company: link.for, job: link.job ?? '' })
    : undefined;

  return (
    <AgencyLayout title={paper?.title ?? t('core.sign.mine')} subtitle={as}>
      <div className="mx-auto max-w-3xl space-y-6">
        {paper && (
          <Sheets letter={paper} code={`${paper.code}, ${t('core.signing.version', { number: paper.version })}`} />
        )}
        <div className="sticky bottom-0 flex border-t border-[var(--border-subtle)] bg-[var(--surface-canvas)] py-3">
          <Link href={TO_SIGN} className={PRIMARY_LINK}>
            {t('core.sign.mine_back')}
          </Link>
        </div>
      </div>
    </AgencyLayout>
  );
}
