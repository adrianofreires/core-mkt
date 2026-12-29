import { moduleText, t } from '../../../web/ui-kit';
import { PortalLayout } from '../layouts/PortalLayout';
import { Others, Turns, inOrder, type Theirs } from '../portal/approvals';
import { PORTAL_H1 } from '../portal/look';
import { None, type Works } from '../portal/works';
import { useFresh } from '../records/fresh';
import { H2 } from '../records/look';

/** What the agency sent to a client to approve. */
export default function PortalApprovals({ kind, list }: { kind: Works; list: Theirs[] }) {
  const { turns, others } = inOrder(list);
  useFresh(['list']);

  return (
    <PortalLayout>
      <div className="space-y-8">
        <h1 className={PORTAL_H1}>{moduleText(`${kind.texts}portal_title`)}</h1>
        {list.length === 0 ? (
          <None text={moduleText(`${kind.texts}portal_none`)} />
        ) : (
          <section className="space-y-3">
            <h2 className={H2}>{t('core.reviews.theirs_waits_you')}</h2>
            <Turns kind={kind} list={turns} />
          </section>
        )}
        {others.length > 0 && <Others kind={kind} list={others} />}
      </div>
    </PortalLayout>
  );
}
