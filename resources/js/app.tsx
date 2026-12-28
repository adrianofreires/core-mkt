import '../css/app.css';
import { createInertiaApp, router } from '@inertiajs/react';
import { loadCatalog } from '../../web/ui-kit';
import { followPages } from './theme';

// Inertia writes its progress bar's styles inline, which the Content Security Policy
// allows only with the nonce of the page.
const nonce = document.querySelector<HTMLMetaElement>('meta[property="csp-nonce"]')?.nonce;

// Without the texts the page still opens, and shows their keys.
await loadCatalog(document.documentElement.dataset.translations ?? '').catch(console.error);

followPages(router);

void createInertiaApp({
    nonce,
    serverHead: true,
    progress: {
        color: 'var(--accent-solid)',
    },
});
