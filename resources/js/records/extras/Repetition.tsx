import { useState } from 'react';
import { Button, IconRepeat, formatDate, moduleText, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { describe, settle, type Repeating } from '../repeat';
import { useWorkdays } from '../workdays';
import { Box } from './Box';
import { RepeatDrawer } from './RepeatDrawer';

interface RepetitionProps {
  address: string;
  texts: string;
  title: string;
  repeating: Repeating;
}

/** The repetition of a record: its rule in words, and when the next one comes. */
export function Repetition({ address, texts, title, repeating }: RepetitionProps) {
  const calendar = useWorkdays();
  const [open, setOpen] = useState(false);
  const { rule, base, date, can, turn, last, born, next_start: start, next_due: due } = repeating;
  const settled = rule && settle(rule, base, calendar);
  const next = {
    ...(born && { date: formatDate(born) }),
    ...(start && { start: formatDate(start) }),
    ...(due && { due: formatDate(due) }),
  };

  return (
    <Box title={t('core.repeat.title')} icon={<IconRepeat />}>
      {rule ? (
        <>
          <p className="text-sm">{describe(rule, base)}.</p>
          <p className={`text-xs tabular-nums ${MUTED}`}>
            {turn > 1 && `${moduleText(`${texts}repeat_turn`, { turn })} `}
            {moduleText(`${texts}${last ? 'repeat_last' : born ? 'repeat_next' : 'repeat_next_done'}`, next)}
          </p>
          {date && date !== settled && settled && (
            <p className="text-xs">{moduleText(`${texts}repeat_changed`, { date: formatDate(settled) })}</p>
          )}
        </>
      ) : (
        <p className={`text-xs ${MUTED}`}>{moduleText(`${texts}repeat_help`)}</p>
      )}
      {can && (
        <Button onClick={() => setOpen(true)}>
          {rule ? t('core.repeat.change') : moduleText(`${texts}repeat_action`)}
        </Button>
      )}
      {open && (
        <RepeatDrawer
          address={address}
          texts={texts}
          title={title}
          repeating={repeating}
          onClose={() => setOpen(false)}
        />
      )}
    </Box>
  );
}
