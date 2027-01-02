// The little of Stripe.js that the page of an invoice uses. Stripe asks that its code always comes from its own address, so there is no
// package for it here, and nobody may keep a copy.

interface StripeElement {
  mount(at: HTMLElement): void;
  destroy(): void;
  on(event: 'ready' | 'loaderror', listener: () => void): void;
}

export interface StripeElements {
  create(kind: 'payment', options: Record<string, unknown>): StripeElement;
  update(options: { setupFutureUsage: 'off_session' | null }): void;
  submit(): Promise<{ error?: { message?: string } }>;
}

export interface Stripe {
  elements(options: Record<string, unknown>): StripeElements;
  confirmPayment(options: {
    elements: StripeElements;
    clientSecret: string;
    confirmParams: { return_url: string };
    redirect: 'if_required';
  }): Promise<{ error?: { message?: string } }>;
}

type Load = (key: string, options?: { locale: string }) => Stripe;

let loading: Promise<Load> | undefined;

/** Loads the code of Stripe once, and only when somebody wants to pay by card. */
export function loadStripe(script: string): Promise<Load> {
  loading ??= new Promise<Load>((resolve, reject) => {
    const tag = document.createElement('script');
    const fail = () => {
      loading = undefined; // Another try asks again.
      tag.remove();
      reject(new Error('The code of the service did not load'));
    };
    tag.src = script;
    tag.onload = () => {
      const made = (window as unknown as { Stripe?: Load }).Stripe;
      if (made) resolve(made);
      else fail();
    };
    tag.onerror = fail;
    document.head.append(tag);
  });

  return loading;
}
