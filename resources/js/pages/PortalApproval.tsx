import { usePage } from '@inertiajs/react';
import { GuestLayout, type GuestProps } from '../layouts/GuestLayout';
import { PortalLayout } from '../layouts/PortalLayout';
import { Approval, Back, type ApprovalProps } from '../portal/Approval';
import { PORTAL_H1 } from '../portal/look';

/** One thing that the agency sent to approve, for who has an account and for who came by a link. */
export default function PortalApproval(props: ApprovalProps) {
  const { guest } = usePage<GuestProps>().props;
  const { kind, sheet } = props;
  if (guest) {
    return (
      <GuestLayout title={sheet.title}>
        <Approval key={sheet.id} {...props} />
      </GuestLayout>
    );
  }

  return (
    <PortalLayout>
      <Approval
        key={sheet.id}
        {...props}
        heading={
          <div>
            <Back kind={kind} />
            <h1 className={PORTAL_H1}>
              <bdi>{sheet.title}</bdi>
            </h1>
          </div>
        }
      />
    </PortalLayout>
  );
}
