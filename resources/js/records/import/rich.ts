import { WEB } from '../../../../web/ui-kit/rich';

const escape = (text: string) =>
  text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

/** A plain text as the small HTML of sdk.Rich, with its addresses as links. */
export function richOf(text: string): string {
  return text
    .replace(/\r/g, '')
    .split(/\n{2,}/)
    .filter((one) => one.trim())
    .map((paragraph) => {
      const lines = paragraph
        .trim()
        .split('\n')
        .map((line) =>
          line
            .split(/(https?:\/\/[^\s<>"]+)/)
            .map((piece) => (piece.startsWith(WEB) ? `<a href="${escape(piece)}">${escape(piece)}</a>` : escape(piece)))
            .join(''),
        );

      return `<p>${lines.join('<br>')}</p>`;
    })
    .join('');
}
