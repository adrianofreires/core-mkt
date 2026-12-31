import type { ReactNode } from 'react';
import { ModuleIcon, type ModuleIconName } from '../../../web/ui-kit';

/** A name after its icon, such as that of a channel, or only the name when it has none. */
export function IconName({ icon, small, children }: { icon?: ModuleIconName; small?: boolean; children: ReactNode }) {
  if (!icon) return children;

  return (
    <span className={`inline-flex min-w-0 max-w-full items-center align-middle ${small ? 'gap-1.5' : 'gap-2'}`}>
      <ModuleIcon name={icon} className={`shrink-0 ${small ? 'size-3.5' : 'size-4'}`} />
      {children}
    </span>
  );
}
