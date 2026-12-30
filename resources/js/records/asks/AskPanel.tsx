import { useState } from 'react';
import { moduleText } from '../../../../web/ui-kit';
import { FormFields } from '../FieldInput';
import { valuesOf } from '../fields';
import { CARD, H2, MUTED } from '../look';
import type { PanelProps } from '../panels';
import { useLook } from './asks';
import { OutlookView } from './OutlookView';

/** A question whose answer is all that somebody wants, such as what a contract was worth on a day: sdk.PanelAsk. */
export function AskPanel({ panel, actions }: PanelProps) {
  const fields = panel.ask?.fields ?? [];
  const [values, setValues] = useState(() => valuesOf(fields));
  const { seen, failed } = useLook(`${actions.slice(0, -'/actions'.length)}/asks/${panel.add}/look`, values);

  return (
    <section className={`${CARD} space-y-4 p-5`}>
      <h2 className={H2}>{moduleText(panel.label)}</h2>
      {panel.ask?.about?.map((line) => (
        <p key={line.key} className={`text-sm ${MUTED}`}>
          {moduleText(line.key, line.values)}
        </p>
      ))}
      <div className="grid items-start gap-5 sm:grid-cols-[12rem_minmax(0,1fr)]">
        <div>
          <FormFields
            form={fields}
            fields={fields}
            values={values}
            errors={{}}
            onChange={(name, value) => setValues((now) => ({ ...now, [name]: value }))}
          />
        </div>
        <OutlookView seen={seen} failed={failed} />
      </div>
    </section>
  );
}

/** What a record changes in another one: sdk.PanelOutlook. */
export function OutlookPanel({ panel }: PanelProps) {
  return (
    <section className={`${CARD} space-y-4 p-5`}>
      <h2 className={H2}>{moduleText(panel.label)}</h2>
      <OutlookView seen={panel.outlook} />
    </section>
  );
}
