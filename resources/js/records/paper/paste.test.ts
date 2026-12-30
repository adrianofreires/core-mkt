// @vitest-environment happy-dom
import { expect, test } from 'vite-plus/test';
import { fromHTML, fromText, guess, namesIn, replaceNames } from './paste';

const FIELDS = [
  { name: 'client.name', group: '' },
  { name: 'client.signer', group: '' },
  { name: 'services.table', group: '', block: true },
];

test('a plain contract gets clauses that number themselves', () => {
  expect(
    fromText(
      'Contract\n\nCLÁUSULA 1 - SERVICES\n1.1. The agency works.\n1.2 And <delivers>.\n\nCláusula Décima Primeira – Payment\nThe client pays.',
    ),
  ).toBe(
    '<p>Contract</p><p data-clause="1">SERVICES</p><p data-clause="2">The agency works.</p>' +
      '<p data-clause="2">And &lt;delivers&gt;.</p><p data-clause="1">Payment</p><p>The client pays.</p>',
  );
});

test('items keep their numbers when ours would be others, because the text may mention them', () => {
  expect(fromText('Clause 1: Services\n1.2. The agency works.')).toBe(
    '<p data-clause="1">Services</p><p>1.2. The agency works.</p>',
  );
});

test('a clause whose whole text is in its first paragraph stays as it is', () => {
  const long = `Cláusula 1ª. ${'The agency works for the client. '.repeat(5).trim()}`;
  expect(fromText(long)).toBe(`<p>${long}</p>`);
});

test('keeps the shape of a page of Word or of Google Docs, and nothing else', () => {
  expect(
    fromHTML(
      '<style>p{color:red}</style><b style="font-weight:normal"><h1><strong>Contract</strong></h1>' +
        '<p style="margin:0">Between <span style="font-weight:700">us</span> and <a href="https://example.com" style="text-decoration:underline">them</a>.</p>' +
        '<p><span style="mso-list:Ignore">·</span>One</p><p><span style="mso-list: Ignore">·</span>Two</p>' +
        '<ul><li><p>Three</p></li><li>Four</li></ul><p><img src="x.png"></p><p>&nbsp;</p>' +
        '<table><tbody><tr><td>Service</td><td><p>Price</p></td></tr></tbody></table><script>alert(1)</script></b>',
    ),
  ).toBe(
    '<h2>Contract</h2><p>Between <strong>us</strong> and them.</p><ul><li><p>One</p></li><li><p>Two</p></li></ul>' +
      '<ul><li><p>Three</p></li><li><p>Four</p></li></ul><p>Service | Price</p>',
  );
});

test('finds the names between braces, and puts the fields that the person chose in their place', () => {
  const html =
    '<p>{client_company}, by {contact_firstname} {<strong>contact_lastname</strong>}, {pix_key}</p><p>{services}</p><p>{client_company}</p>';
  expect(namesIn(html)).toEqual([
    { name: 'client_company', count: 2 },
    { name: 'contact_firstname contact_lastname', count: 1 },
    { name: 'pix_key', count: 1 },
    { name: 'services', count: 1 },
  ]);
  expect(guess('client_company', FIELDS)).toBe('client.name');
  expect(guess('contract_id', FIELDS)).toBe('');
  expect(
    replaceNames(
      html,
      {
        client_company: 'client.name',
        'contact_firstname contact_lastname': 'client.signer',
        services: 'services.table',
        pix_key: '',
      },
      FIELDS,
    ),
  ).toBe(
    '<p><span data-field="client.name"></span>, by <span data-field="client.signer"></span><strong></strong>, {pix_key}</p>' +
      '<div data-field="services.table"></div><p><span data-field="client.name"></span></p>',
  );
});
