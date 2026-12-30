import { useEffect, useState } from 'react';
import { Button, Drawer, Notice, t } from '../../../../web/ui-kit';
import { CARD, MUTED } from '../look';
import { load, type Model } from './paper';

/** The texts that may take the place of that of a record. */
export function useModels(address: string, wanted: boolean) {
  const [models, setModels] = useState<Model[]>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (!wanted) return;
    load<{ models: Model[] }>(`${address}/models`)
      .then((answer) => setModels(answer.models.filter(({ text }) => text)))
      .catch(() => setFailed(true));
  }, [address, wanted]);

  return { models, failed };
}

const OPTION = `${CARD} block w-full p-4 text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]`;

interface StartsProps {
  address: string;
  busy: boolean;
  onModel: (model: Model) => void;
  onPaste: () => void;
  onBlank: () => void;
}

/** The ways to start a text. */
export function Starts({ address, busy, onModel, onPaste, onBlank }: StartsProps) {
  const { models = [], failed } = useModels(address, true);

  return (
    <section className="space-y-4 text-start">
      <p className="text-sm">{t('core.paper.start')}</p>
      {failed && <Notice tone="danger">{t('core.paper.failed')}</Notice>}
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {models.map((model) => (
          <button key={model.id} type="button" disabled={busy} className={OPTION} onClick={() => onModel(model)}>
            <bdi className="block font-medium break-words">{model.name}</bdi>
            <span className={`mt-1 block text-xs ${MUTED}`}>{t('core.paper.start_model')}</span>
          </button>
        ))}
        <button type="button" className={OPTION} onClick={onPaste}>
          <span className="block font-medium">{t('core.paper.start_paste')}</span>
          <span className={`mt-1 block text-xs ${MUTED}`}>{t('core.paper.start_paste_help')}</span>
        </button>
        <button type="button" className={OPTION} onClick={onBlank}>
          <span className="block font-medium">{t('core.paper.start_blank')}</span>
          <span className={`mt-1 block text-xs ${MUTED}`}>{t('core.paper.start_blank_help')}</span>
        </button>
      </div>
    </section>
  );
}

interface ModelsDrawerProps {
  address: string;
  busy: boolean;
  onModel: (model: Model) => void;
  onPaste: () => void;
  onClose: () => void;
}

/** Puts another text in the place of the one that is there. */
export function ModelsDrawer({ address, busy, onModel, onPaste, onClose }: ModelsDrawerProps) {
  const { models, failed } = useModels(address, true);
  const [chosen, setChosen] = useState<Model>();

  return (
    <Drawer
      title={t('core.paper.swap')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={!chosen || busy} onClick={() => chosen && onModel(chosen)}>
            {t('core.paper.swap_action')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <div className="space-y-4 text-sm">
        <p>{t('core.paper.swap_help')}</p>
        {failed && <Notice tone="danger">{t('core.paper.failed')}</Notice>}
        {models?.length === 0 && <p className={MUTED}>{t('core.paper.no_models')}</p>}
        <div role="radiogroup" aria-label={t('core.paper.swap')} className="space-y-2">
          {models?.map((model) => (
            <label key={model.id} className={`${CARD} flex min-h-12 cursor-pointer items-center gap-3 px-4 py-2`}>
              <input
                type="radio"
                name="paper-model"
                checked={chosen?.id === model.id}
                onChange={() => setChosen(model)}
                className="accent-[var(--accent-solid)]"
              />
              <bdi className="min-w-0 break-words">{model.name}</bdi>
            </label>
          ))}
        </div>
        <Button onClick={onPaste}>{t('core.paper.start_paste')}</Button>
      </div>
    </Drawer>
  );
}
