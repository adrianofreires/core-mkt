/** The version in use, for whoever asks for help. */
export function AppVersion({ version }: { version: string }) {
  return (
    <p className="text-xs text-[var(--text-tertiary)]">
      Core MKT <span className="font-mono">{version}</span>
    </p>
  );
}
