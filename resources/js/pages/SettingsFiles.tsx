import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Dialog,
  Notice,
  ProgressBar,
  SelectField,
  formatDate,
  formatDateTime,
  formatList,
  formatSize,
  t,
  type MessageKey,
} from '../../../web/ui-kit';
import { PATH as FILES, type Stored } from '../files/files';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { Row, Rows, SaveBar } from '../settings/parts';

const PATH = '/app/settings/files';
const MB = 1024 * 1024;

type Group = 'image' | 'document' | 'media' | 'design' | 'archive';

interface SettingsFilesProps {
  limits: { mb: number; off: Group[] };
  sizes: number[];
  groups: Group[];
  usage: { used: number; quota: number; most: { name: string; size: number }[]; copied: string; waiting: number };
  deleted: (Stored & { until: string })[];
  server: { stored: boolean; copied: boolean; antivirus: 'on' | 'off' | 'down' };
}

/** What the team may send, how much space it uses, and what it deleted. */
export default function SettingsFiles({ limits, sizes, groups, usage, deleted, server }: SettingsFilesProps) {
  const { user, errors } = usePage<SharedProps & { errors: { off?: string } }>().props;
  const { value, dirty, set, reset } = useDraft(limits);
  const [busy, setBusy] = useState(false);
  const [bin, setBin] = useState(false);
  const save = () =>
    router.put(
      PATH,
      { ...value },
      {
        preserveScroll: true,
        onStart: () => setBusy(true),
        onSuccess: reset,
        onFinish: () => setBusy(false),
      },
    );
  const used = formatSize(usage.used);
  const copies: string[] = [
    t(server.copied ? 'core.files.server_on' : 'core.files.server_off'),
    ...(server.copied && usage.copied
      ? [t('core.files.server_copied', { date: formatDateTime(usage.copied, user.timeZone) })]
      : []),
    ...(server.copied && usage.waiting > 0 ? [t('core.files.server_waiting', { count: usage.waiting })] : []),
  ];
  const states: [MessageKey, string][] = [
    ['core.files.server_storage', t(server.stored ? 'core.files.server_on' : 'core.files.server_off')],
    ['core.files.server_antivirus', t(`core.files.server_${server.antivirus}`)],
    ['core.files.server_copies', copies.join(' · ')],
  ];

  return (
    <SettingsLayout help={t('core.files.help')}>
      <Rows>
        <Row title={t('core.files.space')}>
          {!server.stored ? (
            <p className="text-sm">{t('core.files.space_none')}</p>
          ) : (
            <div className="space-y-3 text-sm">
              <p className="font-medium tabular-nums">
                {usage.quota > 0
                  ? t('core.files.space_used', { used, quota: formatSize(usage.quota) })
                  : t('core.files.space_free', { used })}
              </p>
              {usage.quota > 0 && <ProgressBar value={(usage.used / usage.quota) * 100} />}
              {usage.most.length > 0 && (
                <p className={`text-xs ${MUTED}`}>
                  {t('core.files.space_most', {
                    clients: formatList(
                      usage.most.map(({ name, size }) =>
                        t('core.files.space_client', { name, size: formatSize(size) }),
                      ),
                    ),
                  })}
                </p>
              )}
            </div>
          )}
        </Row>
        <Row title={t('core.files.limit')} about={t('core.files.limit_help')}>
          <div className="max-w-52">
            <SelectField
              label={t('core.files.limit_size')}
              value={value.mb}
              onChange={(event) => set({ mb: Number(event.target.value) })}
            >
              {sizes.map((size) => (
                <option key={size} value={size}>
                  {formatSize(size * MB)}
                </option>
              ))}
            </SelectField>
          </div>
        </Row>
        <Row title={t('core.files.types')} about={t('core.files.types_help')}>
          {groups.map((group) => (
            <CheckboxField
              key={group}
              label={t(`core.files.group_${group}`)}
              hint={t(`core.files.group_${group}_help`)}
              checked={!value.off.includes(group)}
              onChange={(event) =>
                set({
                  off: event.target.checked
                    ? value.off.filter((one) => one !== group)
                    : groups.filter((one) => one === group || value.off.includes(one)),
                })
              }
            />
          ))}
          {errors.off && <Notice tone="danger">{errors.off}</Notice>}
        </Row>
        <Row title={t('core.files.gone')}>
          <p className="text-sm">{t('core.files.gone_help')}</p>
          <Button onClick={() => setBin(true)}>{t('core.files.gone_see')}</Button>
        </Row>
        <Row title={t('core.files.server')} about={t('core.files.server_help')}>
          <dl className="space-y-2 text-sm">
            {states.map(([name, state]) => (
              <div key={name} className="flex flex-wrap justify-between gap-x-4">
                <dt className={MUTED}>{t(name)}</dt>
                <dd className="tabular-nums">{state}</dd>
              </div>
            ))}
          </dl>
        </Row>
      </Rows>
      <SaveBar dirty={dirty} ready={value.off.length < groups.length} busy={busy} onSave={save} onCancel={reset} />
      {bin && (
        <Dialog title={t('core.files.gone_title')} onClose={() => setBin(false)}>
          {deleted.length === 0 ? (
            <p className={`text-sm ${MUTED}`}>{t('core.files.gone_none')}</p>
          ) : (
            <ul className="divide-y divide-[var(--border-subtle)]">
              {deleted.map((file) => (
                <li key={file.id} className="flex items-center gap-3 py-3 text-start text-sm">
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-medium">
                      <bdi>{file.name}</bdi>
                    </p>
                    <p className={`text-xs ${MUTED}`}>
                      {file.from?.name} · {t('core.files.gone_until', { date: formatDate(file.until.slice(0, 10)) })}
                    </p>
                  </div>
                  <Button
                    onClick={() =>
                      router.post(`${FILES}/${file.id}/restore`, {}, { preserveScroll: true, preserveState: true })
                    }
                  >
                    {t('core.files.gone_restore')}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </Dialog>
      )}
    </SettingsLayout>
  );
}
