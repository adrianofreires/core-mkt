import type { ReactNode } from 'react';
import { usePage } from '@inertiajs/react';
import { formatDateTime, t } from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { MUTED } from '../look';
import { roleOf, type Person, type Proof } from './signing';

interface ProofFactsProps {
  person: Person;
  proof: Proof;
  version: number;
  /** The name of the document of a person, in the country of the agency. */
  document: string;
}

/** What the system kept when somebody signed here. */
export function ProofFacts({ person, proof, version, document }: ProofFactsProps) {
  const { user } = usePage<SharedProps>().props;
  const account = proof.secondFactor;
  const facts: [string, ReactNode][] = [
    [t('core.sign.proof_who'), proof.name],
    [document, proof.document],
    [t('core.sign.proof_as'), roleOf(person)],
    [
      t(account || proof.portal ? 'core.sign.proof_account' : 'core.sign.proof_email'),
      <bdi dir="ltr">{proof.email}</bdi>,
    ],
    [t('core.sign.proof_when'), formatDateTime(proof.at, user.timeZone)],
    [t('core.sign.network'), proof.ip && <bdi dir="ltr">{proof.ip}</bdi>],
    [t('core.sign.browser'), proof.browser],
    [
      t(account ? 'core.sign.proof_factor' : 'core.sign.proof_code'),
      t(account || proof.code ? 'core.sign.proof_code_yes' : 'core.sign.proof_code_no'),
    ],
  ];

  return (
    <div className="space-y-3">
      <dl className="grid gap-x-6 gap-y-3 sm:grid-cols-2">
        {facts
          .filter(([, value]) => value)
          .map(([label, value]) => (
            <div key={label} className="min-w-0">
              <dt className={`text-xs ${MUTED}`}>{label}</dt>
              <dd className="mt-0.5 break-words tabular-nums">{value}</dd>
            </div>
          ))}
      </dl>
      <p className={`text-xs ${MUTED}`}>
        {t(
          account
            ? 'core.sign.proof_means_account'
            : proof.portal
              ? 'core.sign.proof_means_portal'
              : proof.code
                ? 'core.sign.proof_means_code'
                : proof.copied
                  ? 'core.sign.proof_means_copied'
                  : 'core.sign.proof_means_link',
        )}{' '}
        {t('core.sign.proof_stays')}
      </p>
      <details>
        <summary className="min-h-8 cursor-pointer rounded focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]">
          {t('core.sign.proof_more')}
        </summary>
        <p className={`mt-1 text-xs ${MUTED}`}>{t('core.sign.proof_phrase')}</p>
        <p className="break-words">{proof.phrase}</p>
        <p className={`mt-2 text-xs ${MUTED}`}>{t('core.signing.version', { number: version })}</p>
        <p dir="ltr" className="font-mono text-xs break-all">
          {t('core.signing.mark_is', { sum: proof.sum })}
        </p>
      </details>
    </div>
  );
}
