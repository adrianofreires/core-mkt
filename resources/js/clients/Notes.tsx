import { Link } from '@inertiajs/react';
import { t } from '../../../web/ui-kit';
import { PrivateNotes, type Note } from '../components/PrivateNotes';
import { CARD } from '../records/look';
import { Reminders } from '../records/extras/Reminders';
import type { About } from '../records/extras/reminders';
import { ANCHOR } from './parts';

interface NotesProps {
  notes: Note[];
  about: About;
  client: string;
  path: string;
}

/** What only this person sees about a client: their notes and their reminders. */
export function Notes({ notes, about, client, path }: NotesProps) {
  return (
    <>
      <PrivateNotes
        notes={notes}
        path={path}
        help={
          <>
            {t('core.client.my_notes_help')}{' '}
            <Link href={`${path}/comments`} className={ANCHOR}>
              {t('core.client.write_to_team')}
            </Link>
          </>
        }
      />
      <div className={CARD}>
        <Reminders about={{ key: about.key, id: client, texts: '', due: '' }} list={about.reminders} />
      </div>
    </>
  );
}
