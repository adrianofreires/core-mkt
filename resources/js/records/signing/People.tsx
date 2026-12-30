import { Button, formatDate, moduleText, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { roleOf, whereAndWhen, type Person } from './signing';

interface PeopleProps {
  people: Person[];
  /** The text is closed, so each one signed it or did not. */
  signs?: boolean;
  onVoid?: (person: Person) => void;
}

export function People({ people, signs, onVoid }: PeopleProps) {
  return (
    <ul className="divide-y divide-[var(--border-subtle)] text-sm">
      {people.map((person, at) => (
        <li key={at} className="flex flex-wrap items-start justify-between gap-x-4 gap-y-1 py-3">
          <div className="min-w-0 flex-1 basis-52 break-words">
            <bdi className="block font-medium">{person.name}</bdi>
            <span className={`block text-xs ${MUTED}`}>{roleOf(person)}</span>
            {person.voided?.map((one) => (
              <p key={one.at} className={`mt-1 text-xs ${MUTED}`}>
                <del>{whereAndWhen(one)}</del> {t('core.signing.voided', { why: one.why ?? '' })}
              </p>
            ))}
          </div>
          {signs && (
            <div className="min-w-0 break-words sm:text-end">
              {person.on ? (
                <>
                  <p className="tabular-nums">{t('core.signing.signed_on', { date: formatDate(person.on) })}</p>
                  {person.place && <p className={`text-xs ${MUTED}`}>{moduleText(person.place)}</p>}
                  {onVoid && person.event && (
                    <Button
                      variant="ghost"
                      className="-ms-3 min-h-8 text-xs sm:ms-0 sm:-me-3"
                      aria-label={`${t('core.signing.void')}: ${person.name}`}
                      onClick={() => onVoid(person)}
                    >
                      {t('core.signing.void')}
                    </Button>
                  )}
                </>
              ) : (
                <p className={person.refused ? 'text-[var(--status-warning)]' : MUTED}>
                  {t(person.refused ? 'core.signing.refused_person' : 'core.signing.waiting_person')}
                </p>
              )}
            </div>
          )}
        </li>
      ))}
    </ul>
  );
}
