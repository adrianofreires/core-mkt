export interface QRCodeProps {
  label: string;
  /** Width and height of the drawing, with its border. */
  size: number;
  /** The dark squares, as the path of an SVG. */
  path: string;
}

export function QRCode({ label, size, path }: QRCodeProps) {
  return (
    <svg role="img" aria-label={label} viewBox={`0 0 ${size} ${size}`} shapeRendering="crispEdges" className="w-52 rounded-md">
      <rect width={size} height={size} fill="var(--qr-light)" />
      <path d={path} fill="var(--qr-dark)" />
    </svg>
  );
}
