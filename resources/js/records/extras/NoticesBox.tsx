import { router } from '@inertiajs/react';
import { Avatar, Button, IconBell, formatList, moduleText, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { inTurn } from '../queue';
import { Box } from './Box';
import type { Subject } from './ReminderDialog';

/** Why a person receives the notices of a record: sdk.Following. */
export interface Following {
  followers: string[] | null;
  takes: boolean;
  follows: boolean;
  can: boolean;
}

interface NoticesBoxProps {
  about: Subject;
  address: string;
  following: Following;
  muted: boolean;
}

const STAY = { preserveScroll: true, preserveState: true };

/** Who follows a record, and whether the person receives its notices. */
export function NoticesBox({ about, address, following, muted }: NoticesBoxProps) {
  const { takes, follows, can } = following;
  const followers = following.followers ?? [];
  const run = (action: string) =>
    inTurn((done) => router.post(`${address}/actions/${action}`, { values: {} }, { ...STAY, onFinish: done }));

  return (
    <Box title={moduleText(`${about.texts}notices`)} icon={<IconBell />}>
      {followers.length > 0 && (
        <p className={`flex items-center gap-2 text-xs ${MUTED}`}>
          {t('core.notices.who_follows')}
          <span className="flex -space-x-1.5 rtl:space-x-reverse" title={formatList(followers)}>
            {followers.slice(0, 5).map((name) => (
              <Avatar key={name} name={name} team />
            ))}
          </span>
          <span className="sr-only">{formatList(followers)}</span>
          {followers.length > 5 && <span className="tabular-nums">+{followers.length - 5}</span>}
        </p>
      )}
      <p className={`text-xs ${MUTED}`}>
        {muted
          ? t('core.notices.is_muted')
          : moduleText(`${about.texts}notices_${takes ? 'taken' : follows ? 'followed' : 'none'}`)}
      </p>
      <div className="flex flex-wrap gap-2">
        {(takes || follows || muted) && (
          <Button
            onClick={() =>
              inTurn((done) =>
                router.put(
                  '/app/notices/mutes',
                  { key: about.key, id: about.id, muted: !muted },
                  { ...STAY, onFinish: done },
                ),
              )
            }
          >
            {t(muted ? 'core.notices.unmute' : 'core.notices.mute')}
          </Button>
        )}
        {can && <Button onClick={() => run('follow')}>{t('core.notices.follow')}</Button>}
        {follows && (
          <Button variant="ghost" onClick={() => run('unfollow')}>
            {t('core.notices.unfollow')}
          </Button>
        )}
      </div>
    </Box>
  );
}
