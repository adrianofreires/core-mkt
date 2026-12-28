import { Link, router, useForm, usePage } from '@inertiajs/react';
import { Button, IconButton, IconX, TextAreaField, t } from '../../../web/ui-kit';
import { moment } from '../components/ClientHistory';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, H2, MUTED } from '../records/look';
import { Reminders } from '../records/extras/Reminders';
import type { About } from '../records/extras/reminders';
import { ANCHOR } from './parts';

export interface Note {
  id: string;
  body: string;
  at: string;
}

const LONGEST = 5000;

interface NotesProps {
  notes: Note[];
  about: About;
  client: string;
  path: string;
}

/** What only this person sees about a client: their notes and their reminders. */
export function Notes({ notes, about, client, path }: NotesProps) {
  const { user } = usePage<SharedProps>().props;
  const form = useForm({ body: '' });

  return (
    <>
      <section aria-labelledby="notes" className={CARD}>
        <div className="border-b border-[var(--border-subtle)] px-5 py-3">
          <h2 id="notes" className={H2}>
            {t('core.client.my_notes')}
          </h2>
          <p className={`text-[13px] ${MUTED}`}>
            {t('core.client.my_notes_help')}{' '}
            <Link href={`${path}/comments`} className={ANCHOR}>
              {t('core.client.write_to_team')}
            </Link>
          </p>
        </div>
        {notes.length > 0 && (
          <ul className="divide-y divide-[var(--border-subtle)]">
            {notes.map((note) => (
              <li key={note.id} className="flex items-start gap-2 py-2 ps-5 pe-3 text-sm">
                <div className="min-w-0 flex-1 py-1.5">
                  <p className="break-words whitespace-pre-line">
                    <bdi>{note.body}</bdi>
                  </p>
                  <time dateTime={note.at} className={`text-xs tabular-nums ${MUTED}`}>
                    {moment(note.at, user.timeZone)}
                  </time>
                </div>
                <IconButton
                  label={t('core.client.note_delete')}
                  onClick={() =>
                    router.delete(`${path}/notes/${note.id}`, {
                      preserveScroll: true,
                      preserveState: true,
                    })
                  }
                >
                  <IconX />
                </IconButton>
              </li>
            ))}
          </ul>
        )}
        <form
          onSubmit={(event) => {
            event.preventDefault();
            form.post(`${path}/notes`, { preserveScroll: true, onSuccess: () => form.reset() });
          }}
          className={`space-y-2 p-5 ${notes.length > 0 ? 'border-t border-[var(--border-subtle)]' : ''}`}
        >
          <TextAreaField
            label={t('core.client.new_note')}
            rows={3}
            maxLength={LONGEST}
            value={form.data.body}
            error={form.errors.body}
            onChange={(event) => form.setData('body', event.target.value)}
          />
          <Button type="submit" disabled={!form.data.body.trim() || form.processing}>
            {t('core.client.note_keep')}
          </Button>
        </form>
      </section>
      <div className={CARD}>
        <Reminders about={{ key: about.key, id: client, texts: '', due: '' }} list={about.reminders} />
      </div>
    </>
  );
}
