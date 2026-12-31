import { CARD, MUTED } from '../records/look';
import { filled, paragraphs, type MessageText, type MessageVersion } from './messages';

interface MessagePreviewProps {
  version: MessageVersion;
  text: MessageText;
  agency: string;
  sender: string;
}

/** An e-mail with example data, as resources/views/mails/notice.html draws it. */
export function MessagePreview({ version, text, agency, sender }: MessagePreviewProps) {
  const subject = filled(text.subject, version.fields);

  return (
    <div lang={version.locale} className={`${CARD} text-sm`}>
      <div className="space-y-0.5 border-b border-[var(--border-subtle)] px-5 py-3 text-xs break-words">
        <p>
          <span className="font-medium">{agency}</span>{' '}
          <bdi dir="ltr" className={MUTED}>
            &lt;{sender}&gt;
          </bdi>
        </p>
        <p>{subject}</p>
      </div>
      <div className="space-y-4 p-5">
        <p className="text-lg leading-snug font-semibold break-words">{subject}</p>
        {paragraphs(filled(text.body, version.fields)).map((one, index) => (
          <p key={index} className="break-words whitespace-pre-line">
            {one}
          </p>
        ))}
        {version.items.length > 0 && (
          <ul className="space-y-1.5">
            {version.items.map((item) => (
              <li key={item} className="underline underline-offset-4">
                {item}
              </li>
            ))}
          </ul>
        )}
        {version.code ? (
          <p dir="ltr" className="font-mono text-2xl font-semibold tracking-[.3em]">
            {version.code}
          </p>
        ) : (
          version.action && (
            <p>
              <span className="inline-block rounded-md border border-[var(--text-primary)] px-4 py-2 font-semibold">
                {version.action}
              </span>
            </p>
          )
        )}
        <p className={`text-xs ${MUTED}`}>{version.footnote}</p>
      </div>
    </div>
  );
}
