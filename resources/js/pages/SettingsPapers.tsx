import { useMemo, useRef, useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, SelectField, TextField, currentLocale, t, type MessageKey, type PaperLook } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { Sheets } from '../records/paper/Sheets';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { Row, Rows, SaveBar } from '../settings/parts';

interface SettingsPapersProps {
  look: PaperLook;
  places: PaperLook['place'][];
  numbers: PaperLook['numbers'][];
  /** For how many years a signed document stays, with 0 for always. */
  keeps: number[];
  maxFooter: number;
  maxMegabytes: number;
}

const IMAGES = ['image/png', 'image/jpeg'];

/** How the documents of the agency look on paper, such as contracts. */
export default function SettingsPapers({ look, places, numbers, keeps, maxFooter, maxMegabytes }: SettingsPapersProps) {
  const { agency, errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const clause = t('core.paper.clause', { number: '{number}' });
  const { value, dirty, set, reset } = useDraft(look);
  // The file that will be the logo, or null to take it away.
  const [logo, setLogo] = useState<{ file: File; preview: string } | null>();
  const [broken, setBroken] = useState(false);
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const shown = logo === undefined ? look.logo : (logo?.preview ?? '');
  const numbered = (one: PaperLook['numbers']) =>
    one === 'words'
      ? `${clause.replaceAll('{number}', '1')}, 1.1`
      : one === 'plain'
        ? '1, 1.1'
        : t('core.paper.numbers_none');

  const choose = (file?: File) => {
    if (!file) return;
    const wrong = !IMAGES.includes(file.type) || file.size > maxMegabytes << 20;
    setBroken(wrong);
    if (wrong) return;
    const reader = new FileReader();
    reader.onload = () => setLogo({ file, preview: reader.result as string });
    reader.readAsDataURL(file);
  };
  const save = () =>
    router.post(
      '/app/settings/papers',
      {
        place: value.place,
        numbers: value.numbers,
        footer: value.footer,
        keep: value.keep ?? 0,
        everyPage: value.everyPage ? 1 : 0,
        justified: value.justified ? 1 : 0,
        removeLogo: logo === null ? 1 : 0,
        ...(logo ? { file: logo.file } : {}),
      },
      {
        forceFormData: true,
        preserveScroll: true,
        onStart: () => setBusy(true),
        onSuccess: () => {
          setLogo(undefined);
          setBroken(false);
        },
        onFinish: () => setBusy(false),
      },
    );
  const letter = useMemo(
    () => ({
      body:
        `<h2>${t('core.paper.sample_title')}</h2><p data-clause="1">${t('core.paper.sample_clause')}</p>` +
        `<p data-clause="2">${t('core.paper.sample_item')}</p>`,
      fields: [],
      look: { ...value, logo: shown },
      agency: agency.name,
      clause,
      locale: currentLocale(),
    }),
    [value, shown, agency.name, clause],
  );
  const logoError = broken ? t('core.brand.logo_invalid', { max: maxMegabytes }) : errors.file;

  return (
    <SettingsLayout help={t('core.paper.look_help')}>
      <Rows>
        <Row title={t('core.paper.logo')} about={t('core.paper.logo_help')}>
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-3">
              {shown && (
                // The paper is white, so a dark logo shows as it will be.
                <span data-theme="light" className="rounded-md bg-[var(--surface-base)] p-2">
                  <img src={shown} alt={agency.name} className="max-h-14 max-w-52 object-contain" />
                </span>
              )}
              <input
                ref={input}
                type="file"
                accept={IMAGES.join(',')}
                aria-label={t('core.paper.logo')}
                hidden
                onChange={(event) => {
                  choose(event.target.files?.[0]);
                  event.target.value = '';
                }}
              />
              <Button onClick={() => input.current?.click()}>
                {shown ? t('core.brand.logo_change') : t('core.clients.logo_choose')}
              </Button>
              {shown && (
                <Button variant="ghost" onClick={() => setLogo(look.logo ? null : undefined)}>
                  {t('core.brand.logo_remove')}
                </Button>
              )}
            </div>
            {logoError ? (
              <p role="alert" className="text-xs text-[var(--status-danger)]">
                {logoError}
              </p>
            ) : (
              <p className={`text-xs ${MUTED}`}>
                {!shown && `${t('core.paper.logo_none')} `}
                {t('core.brand.logo_limits', { max: maxMegabytes })}
              </p>
            )}
          </div>
          <div className="grid items-start gap-4 sm:grid-cols-2">
            <SelectField
              label={t('core.paper.place')}
              value={value.place}
              error={errors.place}
              onChange={(event) => set({ place: event.target.value as PaperLook['place'] })}
            >
              {places.map((one) => (
                <option key={one} value={one}>
                  {t(`core.paper.place_${one}` as MessageKey)}
                </option>
              ))}
            </SelectField>
            {value.place !== 'none' && (
              <SelectField
                label={t('core.paper.sheets')}
                value={value.everyPage ? '1' : ''}
                onChange={(event) => set({ everyPage: event.target.value === '1' })}
              >
                <option value="">{t('core.paper.sheets_first')}</option>
                <option value="1">{t('core.paper.sheets_all')}</option>
              </SelectField>
            )}
          </div>
        </Row>
        <Row title={t('core.paper.writing')} about={t('core.paper.writing_help')}>
          <div className="grid items-start gap-4 sm:grid-cols-2">
            <SelectField
              label={t('core.paper.numbers')}
              value={value.numbers}
              onChange={(event) => set({ numbers: event.target.value as PaperLook['numbers'] })}
            >
              {numbers.map((one) => (
                <option key={one} value={one}>
                  {numbered(one)}
                </option>
              ))}
            </SelectField>
            <SelectField
              label={t('core.paper.align')}
              value={value.justified ? '1' : ''}
              onChange={(event) => set({ justified: event.target.value === '1' })}
            >
              <option value="1">{t('core.paper.align_justified')}</option>
              <option value="">{t('core.paper.align_start')}</option>
            </SelectField>
          </div>
          <TextField
            label={t('core.paper.footer')}
            hint={t('core.paper.footer_help')}
            autoComplete="off"
            maxLength={maxFooter}
            value={value.footer}
            error={errors.footer}
            onChange={(event) => set({ footer: event.target.value })}
          />
        </Row>
        <Row title={t('core.signing.keep_title')} about={t('core.signing.keep_about')}>
          <SelectField
            label={t('core.signing.keep_for')}
            hint={t('core.signing.keep_help')}
            value={String(value.keep ?? 0)}
            error={errors.keep}
            onChange={(event) => set({ keep: Number(event.target.value) })}
          >
            {keeps.map((years) => (
              <option key={years} value={years}>
                {years ? t('core.signing.keep_years', { years }) : t('core.signing.keep_always')}
              </option>
            ))}
          </SelectField>
          <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm">{t('core.signing.keep_lawyer')}</p>
        </Row>
      </Rows>
      <section className="space-y-2">
        <h3 className="text-sm font-medium">{t('core.paper.sample')}</h3>
        <div className="paper-sample">
          <Sheets letter={letter} code="CTR-0001" />
        </div>
      </section>
      <SaveBar
        dirty={dirty || logo !== undefined}
        busy={busy}
        onSave={save}
        onCancel={() => {
          reset();
          setLogo(undefined);
          setBroken(false);
        }}
      />
    </SettingsLayout>
  );
}
