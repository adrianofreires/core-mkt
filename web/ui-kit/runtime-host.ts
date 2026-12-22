// Registers the single host runtime on window.__ERP_HOST__ before React mounts.
// Required so Level 2A hybrid module widgets served from `/vendor/<namespace>/` resolve
// `/runtime/react.js`, `/runtime/jsx-runtime.js`, and `/runtime/ui-kit.js` without
// duplicating React or using inline importmaps under CSP `script-src 'self'` (ADR-04 / EM-36).

export interface ErpHostRuntime {
  React: unknown;
  jsxRuntime: unknown;
  uiKit: Record<string, unknown>;
}

declare global {
  interface Window {
    __ERP_HOST__?: ErpHostRuntime;
  }
}

export function registerErpHostRuntime(runtime: ErpHostRuntime): void {
  window.__ERP_HOST__ = Object.freeze({ ...runtime });
}
