import { useState, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, IconButton, IconX, Notice, t } from '../../../web/ui-kit';
import type { Offer, SharedProps } from '../layouts/AgencyLayout';
import { MovesDialog } from './flow/MovesDialog';
import { FLOATING } from './look';
import { inTurn } from './queue';

export const accept = ({ opens, address = '', values }: Offer) => {
  if (opens) return router.visit(opens);
  inTurn((done) =>
    router.post(address, { values: values ?? {} }, { preserveScroll: true, preserveState: true, onFinish: done }),
  );
};

/** The text of the last change of the page. With an offer it floats, so that the person finds the button. */
export function useSaid(): { notice: ReactNode; bar: ReactNode } {
  const { status, offer } = usePage<SharedProps>().props;
  const [closed, setClosed] = useState<Offer>();
  if (!status || !offer) return { notice: status && <Notice tone="positive">{status}</Notice>, bar: null };

  if (offer.moves) {
    const keep = () => {
      setClosed(offer);
      accept({ ...offer, address: offer.address?.replace(/dates_move$/, 'dates_keep') });
    };

    return {
      notice: <Notice tone="positive">{status}</Notice>,
      bar: offer !== closed && (
        <MovesDialog
          moves={offer.moves}
          onMove={() => {
            setClosed(offer);
            accept(offer);
          }}
          onKeep={keep}
          onClose={() => setClosed(offer)}
        />
      ),
    };
  }

  return {
    notice: null,
    bar: offer !== closed && (
      <div role="status" className={`flex max-w-full flex-wrap items-center gap-2 ps-4 text-sm ${FLOATING}`}>
        <span className="min-w-0 flex-1 py-1 text-start max-md:basis-full">{status}</span>
        <Button
          onClick={() => {
            setClosed(offer);
            accept(offer);
          }}
        >
          {offer.label}
        </Button>
        <IconButton label={t('core.board.close')} onClick={() => setClosed(offer)}>
          <IconX />
        </IconButton>
      </div>
    ),
  };
}
