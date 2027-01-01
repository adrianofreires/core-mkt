import type { ReactNode } from 'react';
import { MUTED } from '../records/look';
import { IconName } from '../records/IconName';
import { RecordCell } from '../records/RecordCell';
import { shortAddress, type Channel } from './channels';
import { ANCHOR } from './parts';

/** A channel, as the team and the client read it. */
export function ChannelRow({ channel, mark, menu }: { channel: Channel; mark?: ReactNode; menu?: ReactNode }) {
  const { name, icon, url, about, custom } = channel;

  return (
    <li className="flex items-start gap-2 py-3.5 ps-5 pe-3 text-start">
      <div className="min-w-0 flex-1 space-y-1">
        <h3 className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm font-medium break-words">
          <IconName icon={icon || undefined}>
            <bdi className="min-w-0">{name}</bdi>
          </IconName>
          {mark}
        </h3>
        <p className="text-sm">
          <a href={url} target="_blank" rel="noreferrer noopener" dir="ltr" className={`${ANCHOR} break-all`}>
            {shortAddress(url)}
          </a>
        </p>
        {about && <p className={`text-[13px] break-words ${MUTED}`}>{about}</p>}
        {custom.length > 0 && (
          <dl className="space-y-1 pt-1 text-[13px]">
            {custom.map((field) => (
              <div key={field.name} className="flex flex-wrap gap-x-4">
                <dt className={`w-full break-words sm:w-36 ${MUTED}`}>{field.name}</dt>
                <dd className="min-w-0 flex-1 break-words">
                  <RecordCell cell={field.cell} statuses={[]} />
                </dd>
              </div>
            ))}
          </dl>
        )}
      </div>
      {menu}
    </li>
  );
}
