import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, GuestViewShell, Notice, formatDate, t } from '../../../web/ui-kit';
import { CheckingLink, EntryLayout, useLinkToken } from '../layouts/EntryLayout';
import type { GuestProps } from '../layouts/GuestLayout';
import { CodeField, Reading, readFirst, type OutPaper, type SignLink } from '../portal/Reading';

const PATH = '/g/sign';

interface GuestSignProps {
  step: '' | 'again' | 'dead';
  link?: SignLink;
  minutes: number;
  max: number;
}

/** The page of who signs a document by a link of their own (EM-111). */
export default function GuestSign({ step, link, minutes, max }: GuestSignProps) {
  const opening = useLinkToken(PATH);

  if (opening) {
    return (
      <EntryLayout title={t('core.sign.page')}>
        <CheckingLink />
      </EntryLayout>
    );
  }
  if (!link || step) {
    return (
      <EntryLayout title={t(step === 'again' ? 'core.guest.again_title' : 'core.guest.dead_title')}>
        <p className="text-sm">{t(step === 'again' ? 'core.sign.again_help' : 'core.sign.dead_help')}</p>
      </EntryLayout>
    );
  }
  if (link.state === 'old' || link.state === 'late' || link.state === 'done') {
    return (
      <EntryLayout title={t(`core.sign.gone_${link.state}`)}>
        <p className="text-sm">
          {t(`core.sign.gone_${link.state}_help`, { date: link.until ? formatDate(link.until) : '' })}
        </p>
      </EntryLayout>
    );
  }
  if (link.locked || !link.paper) return <Unlock hint={link.hint ?? ''} minutes={minutes} />;

  return <Open link={link} paper={link.paper} minutes={minutes} max={max} />;
}

/** Asks for a code before the document, for an agency that chose so. */
function Unlock({ hint, minutes }: { hint: string; minutes: number }) {
  const [code, setCode] = useState('');
  const [sent, setSent] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const post = (path: string, body: Record<string, string>, done?: () => void) => {
    setBusy(true);
    router.post(`${PATH}/${path}`, body, {
      preserveState: true,
      onSuccess: () => {
        setError('');
        done?.();
      },
      onError: (errors) => setError(Object.values(errors)[0] ?? ''),
      onFinish: () => setBusy(false),
    });
  };
  const ask = () =>
    post('code', {}, () => {
      setSent(true);
      setCode('');
    });

  if (!sent) {
    return (
      <EntryLayout title={t('core.sign.locked')}>
        <p className="text-sm break-words">{t('core.sign.locked_help', { email: hint })}</p>
        {error && <Notice tone="danger">{error}</Notice>}
        <Button variant="primary" className="min-h-11 w-full" disabled={busy} onClick={ask}>
          {t('core.guest.send_code')}
        </Button>
      </EntryLayout>
    );
  }

  return (
    <EntryLayout title={t('core.guest.code_title')}>
      <form
        noValidate
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          post('prove', { code });
        }}
      >
        <p className="text-sm break-words">{t('core.guest.code_help', { email: hint, minutes })}</p>
        <CodeField value={code} error={error} onChange={setCode} />
        <Button type="submit" variant="primary" className="min-h-11 w-full" disabled={busy || code.length < 6}>
          {t('core.guest.continue')}
        </Button>
      </form>
      <Button variant="ghost" className="-ms-3" disabled={busy} onClick={ask}>
        {t('core.guest.send_again')}
      </Button>
    </EntryLayout>
  );
}

type OpenProps = Pick<GuestSignProps, 'minutes' | 'max'> & { link: SignLink; paper: OutPaper };

function Open({ link, paper, minutes, max }: OpenProps) {
  const { agency } = usePage<GuestProps>().props;

  return (
    <GuestViewShell
      agencyName={agency.name}
      agencyLogo={agency.logo}
      scopeLabel={link.name ?? ''}
      expiresLabel={link.until ? t('core.guest.until', { date: formatDate(link.until) }) : ''}
      pageTitle={paper.title}
      pageSubtitle={readFirst(link)}
    >
      <Reading path={PATH} link={link} paper={paper} minutes={minutes} max={max} />
    </GuestViewShell>
  );
}
