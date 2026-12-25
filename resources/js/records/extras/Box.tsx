import type { ReactNode } from 'react';

interface BoxProps {
  title: string;
  icon: ReactNode;
  children: ReactNode;
}

/** One of the things beside a record that are not of the record itself. */
export function Box({ title, icon, children }: BoxProps) {
  return (
    <section aria-label={title} className="space-y-2.5 p-5 text-start">
      <h2 className="flex items-center gap-2 text-[13px] font-semibold">
        <span aria-hidden="true" className="inline-flex text-[var(--text-secondary)] [&_svg]:size-4">
          {icon}
        </span>
        {title}
      </h2>
      {children}
    </section>
  );
}
