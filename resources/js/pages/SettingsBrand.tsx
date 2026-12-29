import { useEffect, useRef, useState, type CSSProperties } from 'react';
import { router, usePage } from '@inertiajs/react';
import { AgencyMark, Button, NEUTRAL, accentOf, isColor, t, type Accent } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { ColorField } from '../settings/fields';
import { Row, Rows, SaveBar } from '../settings/parts';

interface SettingsBrandProps {
  color: string;
  /** The style that this brand gives to every page. */
  brandStyle: string;
  maxMegabytes: number;
}

const variables = ({ solid, onSolid, soft, text }: Accent) =>
  ({
    '--accent-solid': solid,
    '--accent-on-solid': onSolid,
    '--accent-soft': soft,
    '--accent-text': text,
  }) as CSSProperties;

export default function SettingsBrand({ color, brandStyle, maxMegabytes }: SettingsBrandProps) {
  const { agency, errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { value, dirty, set, reset } = useDraft({ color });
  // The file that will replace the symbol, or null to take it away.
  const [logo, setLogo] = useState<{ file: File; preview: string } | null>();
  const [broken, setBroken] = useState(false);
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const valid = !value.color || isColor(value.color);
  const accent = value.color && valid ? accentOf(value.color) : NEUTRAL;
  const shown = logo === undefined ? agency.logo : (logo?.preview ?? '');

  // The page keeps the style that it came with, so a new brand takes its place here.
  useEffect(() => {
    const style = document.getElementById('brand');
    if (style && style.textContent !== brandStyle) style.textContent = brandStyle;
  }, [brandStyle]);

  const cancel = () => {
    reset();
    setLogo(undefined);
    setBroken(false);
  };
  const choose = (file?: File) => {
    if (!file) return;
    setBroken(!['image/png', 'image/jpeg'].includes(file.type) || file.size > maxMegabytes << 20);
    if (!['image/png', 'image/jpeg'].includes(file.type) || file.size > maxMegabytes << 20) return;
    const reader = new FileReader();
    reader.onload = () => setLogo({ file, preview: reader.result as string });
    reader.readAsDataURL(file);
  };
  const save = () =>
    router.post(
      '/app/settings/brand',
      { color: value.color, removeLogo: logo === null ? 1 : 0, ...(logo ? { logo: logo.file } : {}) },
      {
        forceFormData: true,
        preserveScroll: true,
        onStart: () => setBusy(true),
        onSuccess: cancel,
        onFinish: () => setBusy(false),
      },
    );
  const logoError = broken ? t('core.brand.logo_invalid', { max: maxMegabytes }) : errors.logo;

  return (
    <SettingsLayout help={t('core.brand.help')}>
      <Rows>
        <Row title={t('core.brand.logo')} about={t('core.brand.logo_help')}>
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-3">
              <span style={variables(accent)}>
                <AgencyMark name={agency.name} image={shown} large />
              </span>
              <input
                ref={input}
                type="file"
                accept="image/png,image/jpeg"
                aria-label={t('core.brand.logo')}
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
                <Button variant="ghost" onClick={() => setLogo(agency.logo ? null : undefined)}>
                  {t('core.brand.logo_remove')}
                </Button>
              )}
            </div>
            {logoError ? (
              <p role="alert" className="text-xs text-[var(--status-danger)]">
                {logoError}
              </p>
            ) : (
              <p className={`text-xs ${MUTED}`}>{t('core.brand.logo_limits', { max: maxMegabytes })}</p>
            )}
          </div>
        </Row>
        <Row title={t('core.brand.color')} about={t('core.brand.color_help')}>
          <div className="flex flex-wrap items-start gap-3">
            <ColorField
              label={t('core.brand.choose')}
              value={value.color}
              error={errors.color}
              onChange={(next) => set({ color: next })}
            />
            {value.color && (
              <Button variant="ghost" className="sm:mt-[26px]" onClick={() => set({ color: '' })}>
                {t('core.brand.neutral')}
              </Button>
            )}
          </div>
          {value.color && valid && accent.solid !== value.color && (
            <p role="status" className="flex items-center gap-2 text-sm">
              <span aria-hidden="true" className="flex shrink-0">
                <span className="size-5 rounded-s" style={{ background: value.color }} />
                <span className="size-5 rounded-e" style={{ background: accent.solid }} />
              </span>
              {t('core.brand.calibrated', { color: accent.solid })}
            </p>
          )}
          <Sample accent={accent} name={agency.name} logo={shown} />
        </Row>
      </Rows>
      <SaveBar dirty={dirty || logo !== undefined} ready={valid} busy={busy} onSave={save} onCancel={cancel} />
    </SettingsLayout>
  );
}

/** What the brand changes, before anyone saves it. */
function Sample({ accent, name, logo }: { accent: Accent; name: string; logo: string }) {
  return (
    <figure className="max-w-sm">
      <div
        aria-hidden="true"
        style={variables(accent)}
        className="space-y-3 rounded-lg border border-[var(--border-strong)] bg-[var(--surface-canvas)] p-3 text-sm"
      >
        <div className="flex items-center gap-2 font-semibold">
          <AgencyMark name={name} image={logo} />
          <span className="truncate">{name}</span>
        </div>
        <div className="flex flex-wrap items-center gap-3 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-base)] p-3 font-medium">
          <span className="rounded-md bg-[var(--accent-solid)] px-3 py-2 text-[var(--accent-on-solid)]">
            {t('core.brand.sample_button')}
          </span>
          <span className="rounded-md bg-[var(--accent-soft)] px-2.5 py-1.5">{t('core.brand.sample_chosen')}</span>
          <span className="text-[var(--accent-text)] underline underline-offset-4">{t('core.brand.sample_link')}</span>
        </div>
      </div>
      <figcaption className={`mt-1.5 text-xs ${MUTED}`}>{t('core.brand.sample')}</figcaption>
    </figure>
  );
}
