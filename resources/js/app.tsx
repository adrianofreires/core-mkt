import '../css/app.css';
import { createInertiaApp } from '@inertiajs/react';

// Inertia writes its progress bar's styles inline, which the Content Security Policy
// allows only with the nonce of the page.
const nonce = document.querySelector<HTMLMetaElement>('meta[property="csp-nonce"]')?.nonce;

void createInertiaApp({
    nonce,
    serverHead: true,
    progress: {
        color: 'var(--accent-solid)',
    },
});
