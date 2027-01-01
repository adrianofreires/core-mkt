// The types of sdk/paying.go and internal/core/modules/paying.go, as the server sends them.

export type PayState =
  'open' | 'late' | 'partly' | 'paid' | 'returned' | 'returned_partly' | 'void' | 'coming' | 'disputed';

export type PayWay = 'pix' | 'boleto' | 'card';

/** gateways.Offer: how the client pays here, when a service charges the invoice. */
export interface Offer {
  ways: PayWay[];
  /** The client paid, and the money is on its way. */
  coming: boolean;
  /** No money is real. */
  test: boolean;
  /** What draws the ways that the client finishes on the page. */
  form?: { kind: 'stripe'; name: string; key: string; script: string; ways: PayWay[] };
}

export interface PayPage {
  number: string;
  title: string;
  to: string;
  /** Who receives the money, and the number of that company. */
  from: string;
  document: string;
  state: PayState;
  due: string;
  currency: string;
  lines: { name: string; amount: number; strong: boolean }[];
  /** What to pay today, or zero. */
  pay: number;
  how: string;
  receipts: { day: string; amount: number }[];
}

export interface Sent {
  /** Empty for a link that somebody copied. */
  email: string;
  by: string;
  at?: string;
  failed?: string;
  opened?: string;
}

/** paylinks.Payment. */
export interface Payment {
  id: string;
  /** The service. */
  name: string;
  way: PayWay | '';
  gross: number;
  fee: number;
  back: number;
  /** What the gross was worth in the balance, when the service exchanged it. Then the fee is in that currency. */
  settled: number;
  settledIn: string;
  paidOn: string;
  day: string;
  coming: boolean;
  disputed: boolean;
  /** Only everything goes back. */
  whole: boolean;
  /** Somebody disconnected the service. */
  gone: boolean;
  /** The last refund that somebody asked for, with its amount and the page where the client says which account they want. */
  asked: '' | 'asked' | 'done' | 'denied';
  amount: number;
  link: string;
}

/** What the team does with the page of a record. */
export interface PayDesk {
  asks: boolean;
  sends: boolean;
  /** The person may turn off the links. */
  stops: boolean;
  mails: boolean;
  copies: boolean;
  closed: boolean;
  email: string;
  locale: string;
  max: number;
  sent: Sent[];
  /** Payments that came by a service and did not fit. */
  waits: { paidOn: string; gross: number; why: string }[] | null;
  /** Money that came by a service, or that is on its way. */
  payments: Payment[] | null;
  /** The person may give it back. */
  refunds: boolean;
  /** The client cannot pay by a service without the number of their company. */
  nameless: boolean;
  currency: string;
}
