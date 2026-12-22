package runtimebridge

import (
	"net/http"
	"strings"
)

// Static same-origin ESM shims re-exporting the single host runtime registered on window.__ERP_HOST__.
// This eliminates inline <script type="importmap"> and preserves strict CSP `script-src 'self'` (ADR-04 / EM-36).
const reactShim = `const H = window.__ERP_HOST__;
if (!H || !H.React) { throw new Error("[core-mkt/runtime] Host React runtime is not initialized."); }
const R = H.React;
export default R;
export const {
  Children, Component, Fragment, Profiler, PureComponent, StrictMode, Suspense,
  cloneElement, createContext, createElement, createRef, forwardRef, isValidElement,
  lazy, memo, startTransition, use, useActionState, useCallback, useContext,
  useDebugValue, useDeferredValue, useEffect, useId, useImperativeHandle,
  useInsertionEffect, useLayoutEffect, useMemo, useOptimistic, useReducer,
  useRef, useState, useSyncExternalStore, useTransition, version
} = R;
`

const jsxRuntimeShim = `const H = window.__ERP_HOST__;
if (!H || !H.jsxRuntime) { throw new Error("[core-mkt/runtime] Host jsx-runtime is not initialized."); }
const J = H.jsxRuntime;
export default J;
export const { Fragment, jsx, jsxs } = J;
`

const uiKitShim = `const H = window.__ERP_HOST__;
if (!H || !H.uiKit) { throw new Error("[core-mkt/runtime] Host @core-mkt/ui-kit runtime is not initialized."); }
const U = H.uiKit;
export default U;
export const getUIKit = () => U;
`

var modules = map[string]string{
	"/runtime/react.js":       reactShim,
	"/runtime/jsx-runtime.js": jsxRuntimeShim,
	"/runtime/ui-kit.js":      uiKitShim,
}

// Handler serves the same-origin ESM shims for Level 2A hybrid module widgets (EM-36).
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		path := strings.TrimSuffix(r.URL.Path, "/")
		body, ok := modules[path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(body))
		}
	})
}
