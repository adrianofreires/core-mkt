// Opens the pages of a running installation in both themes, on a computer and on a phone, and refuses a text that
// is hard to read, whatever else axe finds, and a page that scrolls sideways. It fills the agency first, so that
// the pages have something to show.
// check-themes.mjs <address of the agency> <e-mail> <password> [folder for pictures]
import assert from 'node:assert/strict';
import { mkdirSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { setUpTwoFactor, signIn, startBrowser } from './browser.mjs';

const [address, email, password, pictures] = process.argv.slice(2);
const axe = readFileSync(createRequire(import.meta.url).resolve('axe-core/axe.min.js'), 'utf8');
if (pictures) mkdirSync(pictures, { recursive: true });

// Today on the clock of the agency, which check-image.sh creates. That of UTC is already tomorrow there in the evening.
const TODAY = new Intl.DateTimeFormat('en-CA', { timeZone: 'America/Sao_Paulo' }).format(new Date());
const PHONE = { width: 390, height: 844 };
const COMPUTER = { width: 1280, height: 800 };
const browser = await startBrowser({ viewport: COMPUTER, reducedMotion: 'reduce' });
const { problems } = browser;
const wrong = [];

/** Checks what is on the screen now. */
async function check(page, name) {
  await page.evaluate(axe);
  const found = await page.evaluate(async () => {
    const { violations } = await globalThis.axe.run(document, {
      runOnly: ['wcag2a', 'wcag2aa'],
      resultTypes: ['violations'],
    });
    const lines = violations.flatMap(({ id, nodes }) =>
      nodes.map((node) => `${id}: ${node.target.join(' ')} ${node.any[0]?.message ?? node.failureSummary}`),
    );
    const extra = document.documentElement.scrollWidth - document.documentElement.clientWidth;

    return extra > 0 ? [...lines, `the page is ${extra}px wider than the screen`] : lines;
  });
  wrong.push(...found.map((line) => `${name}: ${line}`));
  if (pictures) await page.screenshot({ path: `${pictures}/${name.replace(/[^a-z0-9]+/gi, '-')}.png` });
}

/** Sends a form as the pages do, and returns the address where it ends. */
const send = (page, path, fields) =>
  page.evaluate(
    async ([path, fields]) => {
      const body = new URLSearchParams();
      for (const [name, values] of Object.entries(fields)) for (const value of [values].flat()) body.append(name, value);
      const token = decodeURIComponent(document.cookie.match(/XSRF-TOKEN=([^;]+)/)?.[1] ?? '');
      const answer = await fetch(path, { method: 'POST', body, headers: { 'X-XSRF-TOKEN': token } });
      if (!answer.ok) throw new Error(`${path} answered ${answer.status}`);
      return new URL(answer.url).pathname;
    },
    [path, fields],
  );
const put = (page, path, body, method = 'PUT') =>
  page.evaluate(
    async ([path, body, method]) => {
      const token = decodeURIComponent(document.cookie.match(/XSRF-TOKEN=([^;]+)/)?.[1] ?? '');
      const headers = { 'Content-Type': 'application/json', 'X-XSRF-TOKEN': token };
      const answer = await fetch(path, { method, body: JSON.stringify(body), headers, redirect: 'manual' });
      if (answer.type !== 'opaqueredirect') throw new Error(`${path} answered ${answer.status}`);
    },
    [path, body, method],
  );
const values = (fields) => Object.fromEntries(Object.entries(fields).map(([name, value]) => [`values[${name}][]`, value]));
const search = async (page, text) =>
  (await page.evaluate(async (q) => (await fetch(`/app/search?${new URLSearchParams({ q })}`)).json(), text)).found;

try {
  const page = await browser.open(address);
  await check(page, 'light sign in');
  await signIn(page, email, password);
  await setUpTwoFactor(page);
  await page.getByRole('heading', { name: 'Home' }).waitFor();

  const day = (days) => new Date(Date.parse(TODAY) + days * 86_400_000).toISOString().slice(0, 10);
  for (const [name, from, to] of [['Founding day', day(1), day(1)], ['Recess', day(20), day(26)], ['Carnival', day(-30), day(-30)]]) {
    await send(page, '/app/settings/holidays', { name, from, to });
  }
  // Three currencies, so that every form with an amount asks for one.
  await put(page, '/app/settings/agency', {
    name: 'Demo', country: 'BR', timeZone: 'America/Sao_Paulo', locale: 'en', currency: 'BRL', currencies: ['EUR', 'USD'], workDays: [0, 1, 2, 3, 4], longDay: 12,
  });
  // A new client opens on its contacts.
  const register = async (fields) =>
    (await send(page, '/app/clients', { kind: 'organization', country: 'BR', ...fields })).replace(/\/contacts$/, '');
  const client = await register({
    name: 'Bakery', document: '11.222.333/0001-81', email: 'hello@bakery.test', locale: 'en', currency: 'EUR', timeZone: 'Europe/Lisbon',
  });
  // One whose document is already wrong when the agency turns the pack of its country on.
  const mistyped = await register({ name: 'Bakery Sul', document: '33.444.555/0001-18' });
  const KINDS = [
    'choice', 'text', 'long', 'rich', 'email', 'phone', 'link', 'number', 'money', 'percent', 'duration', 'rating',
    'date', 'time', 'moment', 'period', 'check', 'color', 'country', 'person', 'people', 'record',
  ];
  for (const kind of KINDS) {
    await send(page, '/app/settings/fields', {
      key: 'core.client', name: `The ${kind}`, kind, width: ['long', 'rich', 'people'].includes(kind) ? 12 : 6, after: 'last',
      help: kind === 'money' ? 'Without taxes.' : '', target: kind === 'record' ? 'core.client' : '',
      ...(kind === 'choice' && { required: 'true', 'options[0][id]': '01990000-0000-7000-8000-000000000001', 'options[0][name]': 'Retail' }),
      ...(['choice', 'money', 'color', 'date', 'person'].includes(kind) && { inList: 'true' }),
    });
  }
  await page.goto(`${address}/app/clients/new`);
  const asked = await page.evaluate(() => JSON.parse(document.querySelector('script[data-page]').textContent).props.custom);
  const answers = {
    choice: '01990000-0000-7000-8000-000000000001', text: 'CT-19', long: 'Pays on the fifth day.', rich: '<p>A <strong>light</strong> tone.</p>',
    email: 'money@studio.test', phone: '+55 11 99999-0000', link: 'https://example.com/folder', number: '12500', money: '2500.50 EUR', percent: '12.5',
    duration: '10.5', rating: '4', date: day(90), time: '09:30', moment: `${day(3)}T14:00`, period: `${day(-90)}..${day(270)}`, check: '0',
    color: '#0F6B5C', country: 'PT', record: client.split('/').at(-1),
  };
  const filled = await register({
    name: 'Studio',
    ...Object.fromEntries(asked.filter(({ text }) => answers[text.slice(4)]).map(({ name, text }) => [`custom[${name}][]`, answers[text.slice(4)]])),
  });
  await send(page, `${client}/contacts`, { name: 'Maria', email: 'maria@bakery.test' });
  await send(page, `${client}/contacts`, { name: 'Peter', jobTitle: 'Finance', locale: 'pt-BR' });
  await send(page, `${client}/notes`, { body: 'Maria decides.\nPeter pays.' });
  await send(page, '/app/settings/fields', { key: 'core.access', name: 'Support PIN', kind: 'text', secret: 'true', width: 6, after: 'last' });
  await send(page, '/app/settings/fields', { key: 'core.access', name: 'Plan', kind: 'text', width: 6, after: 'last' });
  await send(page, `${client}/accesses`, {
    name: 'Hosting', kind: 'hosting', way: 'password', url: 'https://panel.example.com/sign-in', host: 'ftp.example.com', port: '21', username: 'bakery',
    secondFactor: 'Maria receives the code.', 'secrets[password]': 'example-Wheat-41-morning', 'secrets[note]': 'The dog is Rex.',
  });
  await send(page, `${client}/accesses`, { name: 'Ads account', kind: 'ads', way: 'invitation', holder: 'The portfolio of the agency' });
  for (const sent of [{ name: 'Instagram', url: '@oven', about: 'Main shop', inPortal: true }, { name: 'WhatsApp', url: '+1 202 555 0100' }, { name: 'Our marketplace', url: 'shop.example/oven' }]) await send(page, `${client}/channels`, sent);
  await page.goto(`${address}${client}/accesses`);
  const access = await page.evaluate(() => JSON.parse(document.querySelector('script[data-page]').textContent).props.accesses[1].id);
  await send(page, '/app/settings/client-groups', { name: 'Monthly' });
  await send(page, '/app/settings/fields', { key: 'core.brand', name: 'Mascot', kind: 'text', width: 6, after: 'last' });
  for (const [section, content] of Object.entries({
    rules: { room: 'The height of the cup', min: '24 px', never: ['Stretch it'] },
    colors: [
      { name: 'Roast', hex: '#4A2C1D', role: 'main', cmyk: '0 40 61 71', pantone: '4695 C' },
      { name: 'Milk', hex: '#FBF4EA', role: 'background', cmyk: '', pantone: '' },
      { name: 'Copper', hex: '#C2703D', role: 'support', cmyk: '', pantone: '' },
    ],
    fonts: [{ name: 'Recoleta', use: 'titles', from: 'other', styles: 'Bold', url: 'https://example.com/recoleta', instead: 'Georgia' }],
    style: { how: 'Morning light.', avoid: 'Stock photos.', refs: [], links: [{ name: 'Canva', url: 'https://example.com/canva' }] },
    voice: { people: 'Neighbors', traits: ['Friendly'], how: 'Short sentences.', say: ['iced coffee'], avoid: ['dear customer'], never: ['Delivery in 30 minutes'], good: ['Good morning! The oven is on.'] },
  })) {
    await put(page, `${client}/brand/${section}`, { content, revision: 0 });
  }
  await send(page, '/app/modules/brazil/activation', {});

  // The companies of the agency: the first one, which is the whole page, and then a list of them.
  const companies = '/app/settings/companies';
  await page.goto(address + companies);
  await page.getByRole('button', { name: 'Add company' }).waitFor();
  await check(page, 'light the first company');
  await put(page, companies, {
    legalName: 'Demo Publicidade Ltda', name: 'Demo', country: 'BR', document: '12.ABC.345/01DE-35', records: [{ name: 'City', number: '12345' }],
    email: 'hello@demo.test', postalCode: '80000-000', street: 'Rua das Flores', number: '10', city: 'Curitiba', region: 'PR',
  }, 'POST');
  await page.reload();
  const company = `${companies}/${await page.evaluate(() => JSON.parse(document.querySelector('script[data-page]').textContent).props.company.id)}`;
  await page.getByRole('button', { name: 'Add a representative' }).click();
  await page.getByRole('dialog').getByLabel('Full name').waitFor();
  await check(page, 'light a representative');
  await put(page, `${company}/signers`, { name: 'Ana Prado', position: 'Partner', document: '529.982.247-25', signs: true }, 'POST');
  await put(page, `${company}/signers`, { name: 'Rui Prado', signs: true, until: day(-3) }, 'POST');
  await page.reload();
  await check(page, 'light the only company');
  await put(page, companies, { legalName: 'Demo Media Ltd', country: 'PT' }, 'POST');

  await send(page, '/app/settings/fields', { key: 'core.member', name: 'Shift', kind: 'text', width: 6, after: 'last' });
  await page.goto(`${address}/app/projects/new`);
  const me = await page.getByLabel('Lead', { exact: true }).evaluate((field) => field.value);
  const project = await send(page, '/app/projects', values({
    name: 'New website', status: 'active', lead: me, client: client.split('/').at(-1), start: day(-10), due: day(5),
    tab_tasks: '1', tab_checklist: '1', tab_notes: '1', tab_activity: '1', tags: ['Web', 'Urgent'], description: '<p>What the client asked for.</p>',
  }));

  // The catalog, and a contract with everything that one may charge.
  const services = '/app/settings/services';
  await page.goto(address + services);
  await check(page, 'light the first service');
  const social = { name: 'Social media', bill: 'month', money: 'agency', price: 500_000, includes: '12 posts a month\nA monthly report', excludes: 'The money for ads', term: '10 working days', needs: 'Photos of the products' };
  const setup = { name: 'Setup', bill: 'once', money: 'agency', price: 250_000 };
  const ads = { name: 'Money for ads', bill: 'month', money: 'others', price: 300_000 };
  const share = { name: 'Sales', bill: 'share', money: 'agency', percent: 500, base: 'sales of the online shop' };
  for (const { price, ...service } of [social, setup, ads, share]) {
    const prices = price ? [{ amount: price, currency: 'BRL' }, { amount: price / 5, currency: 'EUR' }] : [];
    await put(page, services, { ...service, prices }, 'POST');
  }
  const contract = await send(page, '/app/contracts', values({
    title: 'Social media 2027', client: client.split('/').at(-1), company: company.split('/').at(-1), owner: me, start: '2027-01-15', end: '2028-01-14', at_end: 'warn', currency: 'BRL', fine: '2', interest: '1',
    deal: JSON.stringify({
      lines: [social, setup, ads, share].map((one) => ({ service: '', quantity: one.percent ? 0 : 1, price: 0, percent: 0, base: '', least: 0, includes: '', excludes: '', term: '', needs: '', ...one })),
      every: 1, day: 10, when: 'before', part: 'start', split: 1, first: '', parts: [],
    }),
  }));

  // One that was signed outside, with an adjustment, an addendum that counts, and another in writing.
  const answer = async (record, ask, more) => {
    const form = await page.evaluate(async (path) => (await fetch(path, { headers: { Accept: 'application/json' } })).json(), `${record}/asks/${ask}`);
    await send(page, `${record}/asks/${ask}`, values({ ...Object.fromEntries(form.fields.map(({ name, value }) => [name, value ?? ''])), ...more }));
  };
  await answer(contract, 'task_new', { name: 'Call the client', due: '2027-01-08' });
  await send(page, `${contract}/actions/note_save`, values({ title: 'Payment', text: '<p>They like to pay on day 20.</p>' }));
  const list = crypto.randomUUID();
  await send(page, `${contract}/actions/checklist`, values({ change: JSON.stringify({ op: 'list_add', list, name: 'Before they sign' }) }));
  await send(page, `${contract}/actions/checklist`, values({ change: JSON.stringify({ op: 'item_add', list, items: ['Address', 'Who signs'].map((text) => ({ id: crypto.randomUUID(), text })) }) }));

  const [year, now] = TODAY.split('-').map(Number);
  const month = (back) => new Date(Date.UTC(year, now - 1 - back, 1)).toISOString().slice(0, 10);
  const lastDay = (back) => new Date(Date.UTC(year, now - back, 0)).toISOString().slice(0, 10);
  const months = Array.from({ length: 12 }, (_, at) => ({ month: month(14 - at).slice(0, 7), rate: at === 3 ? -8 : 33 }));
  const run = (more) => ({ name: 'IPCA', from: months[0].month, to: months[11].month, months, percent: 354, value: '3.54', source: 'IPCA, Banco Central', ...more });
  const late = month(2).slice(0, 7);
  const index = {
    name: 'IPCA', publisher: 'IBGE', texts: 'brazil.index.', result: 'late', last: months[11].month, back: run(),
    run: run({ from: months[1].month, to: late, missing: late, months: months.slice(1), percent: 0, value: '0' }),
  };
  const monthly = (price) => JSON.stringify({
    lines: [{ service: '', quantity: 1, percent: 0, base: '', least: 0, ...social, price }],
    every: 1, day: 10, when: 'before', part: 'start', split: 1, first: '', parts: [],
  });
  const signed = await send(page, '/app/contracts', values({
    title: 'Social media 2026', client: client.split('/').at(-1), company: company.split('/').at(-1), owner: me, start: month(11), end: lastDay(0), at_end: 'warn', currency: 'BRL',
    adjust: 'index', adjust_name: 'IPCA', adjust_months: '12', deal: monthly(500_000),
  }));
  await answer(signed, 'sign', { signed_on: month(11), names: 'Ana Prado\nMaria Bakery' });
  await answer(signed, 'adjust', { percent: '4.55', source: 'IPCA', start: month(2) });
  const addenda = '/app/contracts-addenda';
  const addendum = (start, price) =>
    send(page, addenda, values({ contract: signed.split('/').at(-1), start, revision: 0, currency: 'BRL', reason: 'Two more posts.', end: lastDay(0), deal: monthly(price) }));
  await answer(await addendum(month(1), 600_000), 'sign', { signed_on: month(1), names: 'Ana Prado\nMaria Bakery' });
  await page.goto(`${address}${addenda}/new?contract=${signed.split('/').at(-1)}`);
  await page.getByText('What changes').waitFor();
  await check(page, 'light a new addendum');
  const change = await addendum(month(0), 700_000);

  // Its text, which misses the address of the client, and a template with another one.
  const field = (name, tag = 'span') => `<${tag} data-field="${name}"></${tag}>`;
  const words = `<h2>Service agreement</h2><p>Between ${field('agency.legal_name')} and ${field('client.name')}, at ${field('client.address')}.</p><p data-clause="1">Services</p><p data-clause="2">What the agency does, for <strong>${field('values.monthly')}</strong> a month and {contact_pix_key}.</p>${field('services.table', 'div')}${field('paper.signatures', 'div')}`;
  await put(page, `${contract}/paper`, { text: words, seen: 0 });
  await put(page, `${contract}/paper`, { text: words.replace('What the agency does', 'Everything that the agency does'), seen: 1 });
  await send(page, '/app/contracts-templates/contracts', values({ name: 'Social media', text: words }));
  await page.goto(`${address}/app/contracts-templates`);
  const template = await page.getByRole('link', { name: 'Social media' }).getAttribute('href');

  // Only the client signs until the agency chooses otherwise.
  const signs = (enabled) =>
    put(page, '/app/settings/signing', { enabled, agency: true, witness: false, phrase: '', remind: 3, days: 15, visits: true, opens: true });
  await signs(false);

  // A contract that people sign: refused, back to a draft, signed by one of them, and another that everyone signed.
  const waits = [];
  for (const title of ['Website', 'Newsletter']) {
    const path = await send(page, '/app/contracts', values({
      title, client: client.split('/').at(-1), company: company.split('/').at(-1), owner: me, start: month(0), end: lastDay(-11), at_end: 'warn', currency: 'BRL', deal: monthly(400_000),
    }));
    await put(page, `${path}/paper`, { text: `<p>For ${field('client.name')}, ${field('values.monthly')}.</p>${field('paper.signatures', 'div')}`, seen: 0 });
    waits.push(path);
  }
  const [waiting, complete] = waits;
  const step = async (open, run, more, seen) => {
    await page.getByRole('button', { name: open, exact: true }).first().click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: run, exact: true }).waitFor();
    await more?.(dialog);
    await check(page, `light ${open}`);
    await dialog.getByRole('button', { name: run, exact: true }).click();
    await page.getByText(seen).first().waitFor();
  };
  const prepare = (more) => step('Prepare to sign', 'Make the final PDF', more, '0 of 2 signed');
  const both = async (dialog) => { for (const box of await dialog.getByRole('checkbox').all()) await box.check(); };
  await page.goto(`${address}${waiting}?tab=text`);
  await check(page, 'light a draft to sign');
  await prepare((dialog) => dialog.getByLabel('Wait until').fill(day(5)));
  await step('Record a refusal', 'Record a refusal', (dialog) => dialog.getByLabel('What they said').fill('Payment on day 20.'), 'did not want to sign');
  await check(page, 'light a refused contract');
  await step('Go back to draft and change', 'Go back to draft', (dialog) => dialog.getByLabel('Why change it').fill('Payment on day 20.'), 'It is a draft again.');
  await prepare();
  await step('Record a signature', 'Record', (dialog) => dialog.getByRole('checkbox').first().check(), '1 of 2 signed');
  await page.goto(`${address}${complete}?tab=text`);
  await prepare();
  await step('Record a signature', 'Record', both, 'Everyone signed');

  // One that the client signs by a link, and then the agency in the system.
  await signs(true);
  await page.goto(address + companies);
  const other = `${companies}/${await page.evaluate(() => JSON.parse(document.querySelector('script[data-page]').textContent).props.companies.find((one) => one.legalName === 'Demo Media Ltd').id)}`;
  await put(page, `${other}/signers`, { name: 'Lia Prado', position: 'Partner', signs: true, member: me }, 'POST');
  const linked = await send(page, '/app/contracts', values({
    title: 'Blog', client: client.split('/').at(-1), company: other.split('/').at(-1), owner: me, start: month(0), end: lastDay(-11), at_end: 'warn', currency: 'BRL', deal: monthly(300_000),
  }));
  await put(page, `${linked}/paper`, { text: `<p>For ${field('client.name')}, ${field('values.monthly')}.</p>${field('paper.signatures', 'div')}`, seen: 0 });
  await page.goto(`${address}${linked}?tab=text`);
  await prepare();
  await check(page, 'light a document to send');
  await step('Send to sign', 'Send', (dialog) => dialog.getByRole('button', { name: 'See the e-mail' }).click(), 'The document was sent');
  await page.reload();
  const signer = await browser.open(await page.evaluate(async (path) => {
    const token = decodeURIComponent(document.cookie.match(/XSRF-TOKEN=([^;]+)/)?.[1] ?? '');
    const headers = { 'Content-Type': 'application/json', Accept: 'application/json', 'X-XSRF-TOKEN': token };
    const people = JSON.parse(document.querySelector('script[data-page]').textContent).props.signing.now.people;
    const person = people.findIndex(({ side }) => side === 'client');
    return (await (await fetch(`${path}/signing/links`, { method: 'POST', headers, body: JSON.stringify({ person }) })).json()).link;
  }, linked));
  const reading = async (name) => {
    for (const theme of ['light', 'dark']) {
      await signer.evaluate((theme) => { document.documentElement.dataset.theme = theme; }, theme);
      await signer.waitForTimeout(300); // The colors change little by little.
      await check(signer, `${theme} ${name}`);
      await signer.setViewportSize(PHONE);
      await check(signer, `${theme} phone ${name}`);
      await signer.setViewportSize(COMPUTER);
    }
  };
  await signer.getByRole('button', { name: 'Sign', exact: true }).waitFor();
  await reading('a document to sign');
  await signer.getByRole('button', { name: 'Talk to the agency' }).click();
  await signer.getByRole('dialog').getByRole('checkbox').check();
  await reading('asking for a change');
  await signer.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
  await signer.getByRole('button', { name: 'Refuse', exact: true }).click();
  await signer.getByRole('dialog').waitFor();
  await reading('refusing a document');
  await signer.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
  await signer.getByRole('button', { name: 'Sign', exact: true }).click();
  const signing = signer.getByRole('dialog');
  await signing.getByRole('button', { name: 'Sign', exact: true }).click();
  await signing.getByText('Write your full name as it is').waitFor();
  await reading('signing by a link');
  await signing.getByLabel('Write your full name').fill('Maria');
  await signing.getByRole('checkbox').check();
  await signing.getByRole('button', { name: 'Sign', exact: true }).click();
  await signer.getByText('You signed the document').waitFor();
  await reading('a document that somebody signed');
  await page.goto(`${address}/app/to-sign`);
  const mine = await page.getByRole('link', { name: 'Read the document: Blog' }).getAttribute('href');

  const relation = `project:${project.split('/').at(-1)}`;
  for (const [title, more] of [
    ['Draw the pages', { due: day(-2), priority: 'urgent', tags: ['Web'] }],
    ['Write the texts', { due: day(0), priority: 'high', status: 'doing' }],
    ['Take the photos', { due: day(3) }],
    ['Publish the website', { status: 'done' }],
    ...['one', 'two', 'three'].map((name) => [`Publish the post ${name}`, {}]),
  ]) {
    await send(page, '/app/projects-tasks', values({ title, relation, people: me, status: 'todo', priority: 'normal', start: day(-5), ...more }));
  }
  const [{ hits }] = (await search(page, 'Draw')).filter(({ key }) => key === 'projects.task');
  assert.equal(hits.length, 1, 'the search does not find a task');
  const task = `/app/projects-tasks/${hits[0].id}`;
  await send(page, `${task}/actions/part_add`, values({ titles: ['The first page', 'The other pages'] }));
  await send(page, '/app/comments', { key: 'projects.task', id: hits[0].id, text: '<p>Maria approved the first page, but asked for a warmer color on the button at the top.</p>' });
  await send(page, '/app/hours/timer', { key: 'projects.task', id: hits[0].id });

  await send(page, '/app/settings/automations/projects.task.late/run', {});

  const person = `/app/team/${me}`;
  await send(page, `${person}/notes`, { body: 'Likes the mornings.' });
  await page.goto(`${address}/app/invitations`);
  const roles = await page.evaluate(() => JSON.parse(document.querySelector('script[data-page]').textContent).props.roles);
  const role = roles.at(-1).id; // The first one is the owner's.
  await send(page, '/app/invitations', { email: 'new@bakery.test', role });

  // The browser sends the file straight to the storage, and the worker checks it.
  await send(page, '/app/files/links', { key: 'core.client', id: client.split('/').at(-1), url: 'https://drive.google.com/drive/folders/abc', name: 'Brand kit' });
  const picture = await page.screenshot();
  await page.goto(`${address}${task}`);
  await page.locator('input[type=file]').setInputFiles([
    { name: 'home page.png', mimeType: 'image/png', buffer: picture },
    { name: 'broken.png', mimeType: 'image/png', buffer: Buffer.from('not an image') },
    { name: 'program.exe', mimeType: 'application/octet-stream', buffer: Buffer.from('MZ') },
  ]);
  const image = page.getByRole('button', { name: 'home page.png', exact: true });
  await image.waitFor({ timeout: 45_000 }); // The page asks again every 30 seconds, when nothing tells it before.
  await image.click();
  await page.getByRole('dialog').getByRole('img').evaluate((img) => img.decode());
  await check(page, 'light a file');
  await page.keyboard.press('Escape');

  // A piece with the image of the task, two versions, and a comment on a point of the image.
  await send(page, '/app/modules/approvals/activation', {});
  await page.goto(`${address}${task}`);
  await page.getByRole('button', { name: 'Actions of home page.png' }).click();
  await page.getByRole('button', { name: 'Create a piece with this file' }).click();
  const drawer = page.getByRole('dialog', { name: 'New piece' });
  await drawer.getByText('home page.png', { exact: true }).waitFor();
  await drawer.getByLabel('Name', { exact: true }).fill('Post of the oven');
  await drawer.getByLabel('Caption or text (optional)').fill('The oven is on.');
  await check(page, 'light a new piece');
  await drawer.getByRole('button', { name: 'Nobody yet' }).click();
  await page.getByRole('checkbox', { name: 'Demo Owner' }).click();
  await drawer.getByRole('button', { name: 'Send for review' }).click();
  await page.waitForURL(/approvals\/[0-9a-f-]{36}/);
  const piece = new URL(page.url()).pathname;
  const shown = page.getByRole('img', { name: 'home page.png' });
  await shown.waitFor({ timeout: 45_000 });
  await shown.evaluate((img) => img.decode());
  const { x, y } = await shown.boundingBox();
  await page.mouse.click(x + 60, y + 40);
  await page.getByText('Comment about a point of image 1').waitFor();
  await page.getByRole('textbox', { name: /comment/i }).last().fill('The oven is too dark.');
  await page.getByRole('button', { name: 'Comment', exact: true }).click();
  await page.getByRole('button', { name: 'Comment 1', exact: true }).waitFor();
  await check(page, 'light a comment on an image');
  await page.getByRole('button', { name: 'Ask for a change' }).click();
  await page.getByRole('dialog').getByText('Color', { exact: true }).click();
  await check(page, 'light the reasons for a change');
  await page.getByRole('dialog').getByRole('button', { name: 'Ask for a change' }).click();
  await page.getByRole('button', { name: 'Send version 2' }).click();
  await page.getByLabel('What changed (optional)').fill('A lighter oven.');
  await page.getByRole('dialog').getByRole('checkbox').first().check();
  await page.getByRole('dialog').getByLabel('Caption or text (optional)').fill('The oven is on since six.');
  await page.getByRole('dialog').getByRole('button', { name: 'Send version 2' }).click();
  await page.getByText('Version 2 sent.').waitFor();

  // The portal, as one of the contacts sees it.
  for (const area of ['company', 'brand', 'projects', 'approvals', 'accesses', 'contracts']) await put(page, `/app/settings/portal/areas/${area}`, { on: true });
  await put(page, '/app/settings/portal/welcome', { message: 'Everything about your brand is here.', email: 'hello@demo.test', phone: '+55 11 99999-0000' });
  await page.goto(`${address}${client}/contacts`);
  await page.getByRole('button', { name: 'Invite to the portal' }).first().click();
  await page.getByRole('dialog', { name: 'Invite Maria' }).waitFor();
  await check(page, 'light an invitation to the portal');
  await page.getByRole('button', { name: 'Send invitation' }).click();
  await page.getByText('The invitation was sent').waitFor();
  await page.goto(address + project);
  await page.getByRole('button', { name: 'Show to the client' }).click();
  await page.getByRole('dialog').waitFor();
  await check(page, 'light a project to show');
  await page.getByRole('dialog').getByRole('button', { name: 'Show to the client' }).click();
  await page.getByText('The client sees this project now').waitFor();
  await send(page, `${task}/actions/portal_show`, {});
  await send(page, '/app/messages', { key: 'projects.task', id: hits[0].id, text: 'What do you think of the first page?' });
  await page.goto(`${address}${task}`);
  await page.getByRole('button', { name: 'Actions of home page.png' }).click();
  await page.getByRole('button', { name: 'Show to the client' }).last().click();
  await page.getByText('Visible to the client').nth(1).waitFor();
  await page.getByRole('tab', { name: /With the client/ }).click();
  await page.getByText('What do you think of the first page?').waitFor();
  await check(page, 'light a conversation with the client');

  // Two contracts go to the client: one that everyone signed, and one that waits for the agency.
  await page.goto(address + signed);
  await page.getByRole('button', { name: 'More' }).first().click();
  await page.getByRole('button', { name: 'Show in the portal' }).click();
  await page.getByRole('dialog').waitFor();
  await check(page, 'light a contract to show');
  await page.getByRole('dialog').getByRole('button', { name: 'Show to the client' }).click();
  await page.getByText('The client sees this contract now').waitFor();
  await send(page, `${linked}/actions/portal_show`, {});
  await send(page, '/app/messages', { key: 'contracts.contract', id: signed.split('/').at(-1), text: 'This is the contract that we signed.' });

  // The piece goes to the client, who answers in the portal or by a link.
  await put(page, '/app/settings/portal/links', { on: true });
  await put(page, `${client}/approval-links`, { on: true });
  await page.goto(`${address}${client}/contacts`);
  await page.getByRole('switch', { name: /^Maria/ }).click();
  await page.getByRole('switch', { name: /^Maria/, checked: true }).waitFor();
  await page.goto(address + piece);
  await page.getByRole('button', { name: 'Approve', exact: true }).click();
  await page.getByRole('button', { name: 'Send to the client' }).click();
  await page.getByRole('dialog', { name: 'Send to the client' }).getByRole('checkbox', { name: /^Maria/ }).waitFor();
  await page.getByRole('dialog').getByLabel('Message to the client (optional)').fill('The first post of the campaign.');
  await check(page, 'light a piece to send');
  await page.getByRole('dialog').getByRole('button', { name: 'Send to the client' }).click();
  await page.getByText('Version 2 sent to').waitFor();
  const byLink = page.waitForResponse((answer) => answer.url().endsWith('/client/links'));
  await page.getByRole('button', { name: 'Copy the link' }).click();
  const guest = await browser.open((await (await byLink).json()).link);
  await guest.getByRole('button', { name: 'Send the code' }).waitFor();
  await check(guest, 'light a link');

  // Two announcements: a loud one for everybody, and one that asks for an answer.
  await put(page, '/app/settings/portal/announcements', { on: true });
  const everybody = { by: 'all', ids: [] };
  const news = { html: '<p>The agency stops on December 31.</p>', from: null, until: null, loud: true, confirms: false, byMail: false, draft: false, again: false, revision: 0 };
  await send(page, '/app/announcements', { ...news, title: 'End of the year', team: everybody, clients: everybody });
  await send(page, '/app/announcements', { ...news, title: 'A new rule', team: everybody, clients: null, confirms: true });

  await put(page, `${client}/channel-filling`, { on: true });

  // One access for the portal to show.
  await send(page, `${client}/accesses/${access}/portal`, {});

  const outside = await browser.open(`${address}/auth/portal/login`);
  await outside.getByRole('heading', { name: 'Sign in to the portal' }).waitFor();
  await check(outside, 'light sign in to the portal');
  await page.goto(`${address}${client}/contacts`);
  await page.getByRole('button', { name: 'See as a client' }).click();
  await page.getByRole('button', { name: 'A contact with every area' }).click();
  await page.waitForURL(/\/portal$/);
  for (const theme of ['light', 'dark']) {
    for (const path of [
      '/portal', '/portal/projects', project.replace('/app/', '/portal/'), '/portal/tasks', `/portal/tasks/${hits[0].id}`, '/portal/company', '/portal/brand', '/portal/files', '/portal/account',
      '/portal/approvals', piece.replace('/app/', '/portal/'), '/portal/accesses', '/portal/announcements',
      '/portal/contracts', signed.replace('/app/', '/portal/'), linked.replace('/app/', '/portal/'),
    ]) {
      await page.goto(address + path);
      await page.getByRole('heading', { level: 1 }).waitFor();
      await page.evaluate((theme) => { document.documentElement.dataset.theme = theme; }, theme);
      await check(page, `${theme} ${path.replaceAll(/[0-9a-f-]{36}/g, 'x')}`);
      await page.setViewportSize(PHONE);
      await check(page, `${theme} phone ${path.replaceAll(/[0-9a-f-]{36}/g, 'x')}`);
      await page.setViewportSize(COMPUTER);
    }
    await page.goto(`${address}/portal/files?search=nothing-has-this-name`);
    await page.getByText('No file with these choices.').waitFor();
    await page.evaluate((theme) => { document.documentElement.dataset.theme = theme; }, theme);
    await check(page, `${theme} no file of the client`);
    // The menu of the portal: a group of the bar, and every page at once on a phone.
    await page.getByRole('button', { name: 'Work', exact: true }).click();
    await page.getByRole('link', { name: 'Projects', exact: true }).waitFor();
    await check(page, `${theme} a group of the menu of the portal`);
    await page.keyboard.press('Escape');
    await page.setViewportSize(PHONE);
    await page.getByRole('button', { name: /^Menu/ }).first().click();
    await page.getByRole('dialog', { name: 'Menu' }).waitFor();
    await check(page, `${theme} the menu of the portal on a phone`);
    await page.keyboard.press('Escape');
    await page.setViewportSize(COMPUTER);
  }
  await page.getByRole('button', { name: 'Exit' }).click();
  await page.waitForURL(/\/app\/clients\//);
  // Inertia goes to another part of the system with a 409, which the browser reports as an error.
  problems.splice(0, Infinity, ...problems.filter((line) => !line.includes('409 (Conflict)')));

  // The finances: an account in each of two currencies, and an entry of each kind.
  await send(page, '/app/modules/finance/activation', {});
  const id = (path) => path.split('/').at(-1);
  const bank = await send(page, '/app/finance-accounts', values({ name: 'Bank', kind: 'checking', company: id(company), opened_on: month(1), opening: '12500 BRL' }));
  const abroad = await send(page, '/app/finance-accounts', values({ name: 'Abroad', kind: 'abroad', company: id(company), opened_on: month(1), opening: '800 USD' }));
  await send(page, '/app/finance', values({ kind: 'in', title: 'Monthly fee', account: id(bank), amount: '4500', category_in: 'retainers', client: id(client), paid: 'yes', paid_on: month(0) }));
  await send(page, '/app/finance', values({ kind: 'move', title: 'Exchange', account: id(abroad), to: id(bank), amount: '100', to_amount: '540.20', paid: 'yes', paid_on: month(0) }));
  // A list of names has a field for a new one, with groups or without.
  for (const [path, label] of [['/app/projects-tasks/channels', 'New channel'], ['/app/finance-accounts/areas', 'New area']]) {
    await page.goto(address + path);
    await page.getByRole('textbox', { name: label }).fill('Social');
  }
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.getByText('List saved.').waitFor();
  const unpaid = await send(page, '/app/finance', values({ kind: 'out', title: 'Accountant', account: id(bank), amount: '650', category_out: 'accountant', paid: 'no', due_on: month(1), repeat: 'month' }));
  assert.match(unpaid, /^\/app\/finance\/[0-9a-f-]{36}$/, 'the finances refused what the form sends');

  // What the agency spends for a client, with a tax invoice in its own name.
  await send(page, '/app/finance', values({ kind: 'out', title: 'Ads', account: id(bank), amount: '900', category_out: 'client-ads', client: id(client), paid: 'yes', paid_on: month(0), supplier: 'Network', supplier_receipt: '12', receipt_on: 'agency' }));
  const entrusted = `/app/finance-clients/${id(client)}`;

  const card = await send(page, '/app/finance-accounts', values({ name: 'Card', kind: 'card', company: id(company), closes_day: '25', due_day: '5', pays_from: id(bank) }));
  const purchase = await send(page, '/app/finance', values({ kind: 'out', title: 'Monitor', account: id(card), amount: '1200', category_out: 'equipment', paid_on: month(0), parts: '3' }));
  await page.goto(`${address}${card}`);
  const bill = await page.getByRole('link', { name: /^Bill of Card/ }).first().getAttribute('href');

  // An invoice that is late, and another one from which a bank and a tax took a part.
  const charge = (title, more) => send(page, '/app/finance-invoices', values({ client: id(client), charges: 'work', title, account: id(bank), amount: '1000', category: 'retainers', belongs: month(1), theirs: '300', theirs_category: 'client-ads', due_on: month(1), parts: '1', fine: '2', interest: '1', withheld: '4.65', ...more }));
  const charged = await charge('Campaign');
  const received = await charge('Site', { due_on: month(0) });
  // The page where the client reads it, by a link.
  await page.goto(address + charged);
  await page.getByRole('button', { name: 'Send to the client' }).click();
  await page.getByRole('dialog').waitFor();
  await check(page, 'light an invoice to send');
  await page.keyboard.press('Escape');
  await page.goto(address + '/app/settings/payments');
  await page.getByRole('button', { name: 'Connect Asaas' }).click();
  await page.getByRole('dialog').waitFor();
  await check(page, 'light the key of a service');
  await page.goto(address + charged);
  const payLink = page.waitForResponse((answer) => answer.url().endsWith('/paying/link'));
  await page.getByRole('button', { name: 'Copy the link' }).click();
  const payer = await browser.open((await (await payLink).json()).link);
  await payer.getByRole('heading', { name: 'How to pay' }).waitFor();
  await check(payer, 'light an invoice by a link');
  await payer.setViewportSize(PHONE);
  await check(payer, 'light an invoice by a link on a phone');
  await page.goto(address + received);
  await page.getByRole('button', { name: 'Register payment' }).first().click();
  await page.getByRole('dialog').getByLabel('How much arrived').fill('1200');
  await page.getByText('Did not arrive', { exact: true }).waitFor();
  await check(page, 'a payment of an invoice');
  await page.getByRole('button', { name: 'Register the payment' }).click();
  await page.getByText('The payment was registered.').waitFor();

  const paths = [
    '/app/finance-invoices', '/app/finance-invoices?tab=all', '/app/finance-invoices/new', `/app/finance-invoices/new?charges=client&client=${id(client)}`, '/app/finance-invoices/ready', charged, `${charged}/paying`, `${charged}/edit`, received, `${received}?tab=activity`, `${client}/finance-invoices`,
    card, `${card}/edit`, `/app/finance/new?account=${id(card)}`, purchase, `${purchase}/edit`, bill, `${bill}/edit`,
    '/app/finance/overview', '/app/finance/overview?by=money', '/app/finance/reports', '/app/finance/reports?mode=accounting', '/app/finance/reports?mode=accounting&per=before', '/app/finance/reports?view=clients', '/app/finance/reports?mode=accounting&view=clients', '/app/finance/reports?mode=accounting&view=risks', '/app/finance/reports?view=cash', '/app/finance/reports?mode=accounting&view=cash', '/app/finance/reports?view=close', '/app/finance/statement', '/app/finance/payables', '/app/finance/payables?tab=receipt', '/app/finance/new?list=payables', '/app/finance-clients', entrusted, '/app/finance', '/app/finance?repeat=yes', '/app/finance/new', unpaid, `${unpaid}/edit`, `${unpaid}?tab=activity`, '/app/finance/categories', '/app/finance-accounts/areas', '/app/finance-accounts', '/app/finance-accounts/new', bank, `${client}/finance`,
    '/app/settings/portal', '/app/approvals', '/app/approvals?tab=all', '/app/approvals?new=1', '/app/approvals/reasons', piece, `${client}/approvals`,
    '/app/announcements', '/app/announcements/all', '/app/announcements/new',
    '/app', '/app/clients', client, `${client}/edit`, filled, `${filled}/edit`, '/app/clients/new', '/app/contacts', '/app/clients/import',
    ...['contacts', 'contacts/new', 'brand', 'channels', 'channels/new', 'projects', 'projects-tasks', 'files', 'comments', 'notes', 'history', 'accesses', 'accesses/new', `accesses/${access}`].map((tab) => `${client}/${tab}`),
    '/app/settings/client-groups', '/app/settings/clients', '/app/settings/files', '/app/settings/accesses', '/app/settings/fields?of=core.access', mistyped, `${mistyped}/edit`, '/app/modules', '/app/settings/country/brazil',
    '/app/contracts', '/app/contracts/overview', '/app/contracts/new', contract, `${contract}/edit`, ...['charges', 'activity', 'tasks', 'checklist', 'notes'].map((tab) => `${contract}?tab=${tab}`), `${client}/contracts`, services, '/app/contracts/types',
    ...['', '?tab=term', '?tab=charges', '?tab=projects', '?tab=activity', '?tab=comments', '/edit'].map((tab) => signed + tab), change, `${change}?tab=text`, waiting, `${waiting}?tab=text`, `${complete}?tab=text`, `${linked}?tab=text`, `${linked}?tab=activity`, '/app/to-sign', mine, '/app/settings/signing', '/app/settings/codes', '/app/contracts?tab=waiting', `${change}/edit`,
    `${contract}?tab=text`, '/app/contracts-templates', template, '/app/settings/papers',
    '/app/projects', '/app/projects/new', project,
    ...['tasks', 'stages', 'checklist', 'files', 'notes', 'comments', 'activity', 'hours'].map((tab) => `${project}?tab=${tab}`),
    '/app/projects-tasks', '/app/projects-tasks?tab=all&status=', '/app/projects-tasks?tab=all&status=&view=board',
    '/app/projects-tasks?tab=all&status=&view=calendar', '/app/projects-tasks?tab=all&status=&view=timeline', '/app/projects-tasks?new=1',
    task, `${task}?tab=comments`, `${task}?tab=activity`,
    '/app/hours', '/app/hours/mine', '/app/hours/team', '/app/notices', '/app/reminders', '/app/notices/preferences',
    '/app/account/profile', '/app/account/appearance', '/app/two-factor', '/app/sessions',
    '/app/settings/agency', '/app/settings/payments', '/app/settings/invoices', companies, company, `${companies}/new`, '/app/settings/brand', '/app/settings/fields', '/app/settings/fields?of=projects.task', '/app/settings/tags', '/app/settings/holidays', '/app/roles',
    '/app/team', person, `${person}/edit`, ...['access', 'projects', 'projects-tasks', 'hours', 'notes'].map((tab) => `${person}/${tab}`),
    '/app/invitations', '/app/invitations?new=1', `/app/roles/new?from=${role}`, '/app/projects-templates',
    '/app/projects-tasks/statuses', '/app/projects-tasks/channels',
    '/app/settings/automations', ...['projects.task.late', 'projects.task.bare', 'core.hours.timer'].map((rule) => `/app/settings/automations/${rule}`),
    '/app/settings/messages', ...['reset', 'assigned'].map((template) => `/app/settings/messages/${template}`),
  ];
  for (const theme of ['light', 'dark']) {
    await page.setViewportSize(COMPUTER);
    await page.goto(`${address}/app/account/appearance`);
    if (theme === 'dark') { // Everyone starts with the light one.
      const saved = page.waitForResponse((answer) => answer.request().method() === 'PUT');
      await page.getByRole('radio', { name: /^Dark/ }).check();
      await saved;
    }
    await page.reload();
    assert.equal(await page.locator('html').getAttribute('data-theme'), theme, 'the theme does not last');

    // Two pages at a time, which share the session.
    const queue = [...paths];
    await Promise.all(
      [page, await page.context().newPage()].map(async (one) => {
        one.setDefaultTimeout(10_000);
        for (let path = queue.shift(); path; path = queue.shift()) {
          await one.setViewportSize(COMPUTER);
          const answer = await one.goto(address + path);
          assert.equal(answer.status(), 200, `${path} answered ${answer.status()}`);
          await one.getByRole('heading', { level: 1 }).waitFor();
          await one.evaluate(() => document.fonts.ready);
          await check(one, `${theme} ${path.replaceAll(/[0-9a-f-]{36}/g, 'x')}`);
          await one.setViewportSize(PHONE);
          await check(one, `${theme} phone ${path.replaceAll(/[0-9a-f-]{36}/g, 'x')}`);
        }
      }),
    );

    await page.setViewportSize(COMPUTER);
    await page.goto(`${address}/app/settings/fields`);
    await page.getByRole('button', { name: 'The choice', exact: true }).click();
    await page.getByRole('dialog', { name: 'Edit the field' }).waitFor();
    await check(page, `${theme} a custom field`);
    await page.goto(address + services);
    await page.getByRole('button', { name: /^Social media/ }).click();
    await page.getByRole('dialog').getByLabel('Name').waitFor();
    await check(page, `${theme} a service`);
    await page.goto(`${address}${contract}?tab=text`);
    await page.getByRole('button', { name: 'Record it as signed outside' }).click();
    await page.getByRole('dialog').waitFor();
    await check(page, `${theme} a signature made outside`);
    await page.goto(`${address}${waiting}?tab=text`);
    await page.getByRole('button', { name: 'Record a signature' }).click();
    await page.getByRole('dialog').waitFor();
    await check(page, `${theme} a signature`);
    await page.setViewportSize(PHONE);
    await check(page, `${theme} phone a signature`);
    await page.setViewportSize(COMPUTER);
    await page.goto(`${address}${complete}?tab=text`);
    for (const more of await page.locator('summary').all()) await more.click();
    await page.getByRole('button', { name: /^Void: / }).first().click();
    await page.getByRole('dialog').waitFor();
    await check(page, `${theme} a signature that was a mistake`);
    await page.goto(`${address}${linked}?tab=text`);
    for (const more of await page.locator('summary').all()) await more.click();
    await check(page, `${theme} the proof of a signature`);
    await page.goto(`${address}${signed}?tab=term`);
    for (const line of await page.locator('summary').all()) await line.click();
    await check(page, `${theme} the details of what counted`);
    await page.getByRole('button', { name: 'Change contract' }).click();
    await page.setViewportSize(PHONE);
    await check(page, `${theme} phone what changes a contract`);
    await page.getByRole('button', { name: /^Adjust the values/ }).last().click();
    // The service outside never answers here, so the page gets an answer as the server writes it.
    await page.route('**/asks/adjust/find', (route) => route.fulfill({ json: { indices: [index] } }));
    await page.getByRole('button', { name: 'Search', exact: true }).click();
    await page.getByText('is not out yet').waitFor();
    await check(page, `${theme} phone a month that is not out`);
    await page.getByRole('button', { name: /^Use it until/ }).click();
    await page.getByText('See the 12 months').click();
    await check(page, `${theme} phone the months of an index`);
    await page.getByLabel('Percentage').fill('-3');
    await page.getByRole('checkbox', { name: 'Lower the value anyway' }).waitFor();
    await check(page, `${theme} phone an adjustment`);
    await page.setViewportSize(COMPUTER);
    await check(page, `${theme} an adjustment`);
    await page.goto(`${address}${contract}?tab=text`);
    for (const name of ['Complete', 'Change', 'Change to another text', 'Versions of the text']) {
      await page.getByRole('button', { name, exact: true }).click();
      await page.getByRole('dialog').waitFor();
      if (name === 'Versions of the text') await page.getByText('Everything that the agency does').last().waitFor();
      await check(page, `${theme} the text of a contract, ${name}`);
      await page.keyboard.press('Escape');
      await page.getByRole('dialog').waitFor({ state: 'detached' });
    }
    await page.getByRole('button', { name: 'Preview', exact: true }).click();
    await page.getByText('Place to sign').waitFor({ state: 'hidden' });
    await check(page, `${theme} the preview of a contract`);
    await page.setViewportSize(PHONE);
    await check(page, `${theme} phone the preview of a contract`);
    await page.getByRole('button', { name: 'Write', exact: true }).click();
    await page.getByRole('button', { name: 'Insert a field' }).click();
    await page.getByRole('dialog').waitFor();
    await check(page, `${theme} phone the fields of a text`);
    await page.setViewportSize(COMPUTER);
    await page.goto(`${address}/app/contracts/new`);
    await page.getByRole('button', { name: 'Choose from the catalog' }).click();
    for (const name of ['Social media', 'Setup']) await page.getByRole('dialog').getByRole('checkbox', { name }).check();
    await check(page, `${theme} the catalog in a contract`);
    await page.getByRole('dialog').getByRole('button', { name: /^Add/ }).click();
    await page.getByRole('dialog').waitFor({ state: 'detached' });
    await check(page, `${theme} a contract in writing`);
    await page.setViewportSize(PHONE);
    await check(page, `${theme} phone a contract in writing`);
    await page.setViewportSize(COMPUTER);
    await page.goto(`${address}${client}/accesses`);
    await page.getByText('example-Wheat').waitFor({ state: 'detached' });
    await page.getByRole('button', { name: 'See the password of Hosting' }).click();
    await page.getByText('example-Wheat-41-morning').waitFor();
    await page.getByText('The dog is Rex.').waitFor();
    await check(page, `${theme} a password in sight`);
    await page.getByRole('button', { name: 'Hide' }).click();
    await page.getByText('example-Wheat').waitFor({ state: 'detached' });
    await page.getByRole('button', { name: 'Options of Hosting' }).click();
    await page.getByRole('button', { name: 'See the record' }).click();
    await page.getByText('saw the password').first().waitFor();
    await check(page, `${theme} the record of a password`);
    await page.goto(`${address}${client}/brand`);
    await page.getByText('Delivery in 30 minutes').waitFor();
    await page.getByText('Recoleta').first().waitFor();
    await page.goto(address + task);
    await page.getByRole('button', { name: 'See the brand' }).click();
    await page.getByRole('dialog').getByText('Roast').waitFor();
    await check(page, `${theme} the brand from a task`);
    await page.goto(`${address}/app/approvals?tab=all`);
    await page.getByRole('button', { name: 'Images' }).click();
    await check(page, `${theme} the images of the pieces`);
    await page.goto(address + piece);
    await page.getByRole('button', { name: 'Compare' }).click();
    await page.getByRole('button', { name: 'Close the comparison' }).waitFor();
    await check(page, `${theme} the comparison of two versions`);
    for (const tab of ['Details', 'History']) {
      await page.getByRole('button', { name: tab, exact: true }).click();
      await check(page, `${theme} the ${tab.toLowerCase()} of a piece`);
    }
    await page.goto(`${address}/app/settings/fields?of=core.access`);
    await page.getByRole('button', { name: 'New field' }).click();
    await page.getByRole('checkbox', { name: /^Secret/ }).waitFor();
    await check(page, `${theme} a new field of an access`);
    await page.goto(`${address}/app/clients`);
    await page.getByRole('button', { name: /^Filters/ }).click();
    await page.getByRole('button', { name: 'The money' }).last().click();
    await check(page, `${theme} the filter of a custom field`);

    await page.goto(`${address}/app`);
    await page.getByRole('heading', { name: 'Home' }).waitFor();
    await page.keyboard.press('Control+k');
    const field = page.getByRole('combobox');
    await field.fill('publish');
    await page.getByRole('option', { name: 'Publish the website' }).waitFor();
    await check(page, `${theme} search`);
    await field.fill('asked');
    await page.getByRole('option', { name: 'What the client asked for' }).waitFor();
    await field.fill('maria');
    await page.getByRole('option', { name: 'Maria Bakery' }).waitFor();
    await page.getByRole('option', { name: 'Comment: Maria approved' }).waitFor();
    await check(page, `${theme} search inside the texts`);
    await field.fill('zzzz');
    await page.getByText('Nothing found').waitFor();
    await check(page, `${theme} search without results`);
    await page.keyboard.press('Escape');
    await field.waitFor({ state: 'detached' });

    await page.keyboard.press('c');
    await page.getByRole('group', { name: 'Create' }).getByRole('button', { name: 'Announcement' }).waitFor();
    await check(page, `${theme} what to create`);
    await page.setViewportSize(PHONE);
    await check(page, `${theme} phone what to create`);
    await page.setViewportSize(COMPUTER);
    await page.keyboard.press('Escape');
    await page.getByRole('button', { name: 'Stop and save' }).click();
    await page.getByRole('button', { name: 'Start the timer' }).click();
    await page.getByRole('button', { name: 'What is it about?' }).click();
    await page.getByRole('dialog', { name: 'What are you working on?' }).getByRole('searchbox').fill('Draw');
    await page.getByRole('dialog').getByRole('button', { name: 'Draw the pages' }).waitFor();
    await check(page, `${theme} what the timer is about`);
    await page.getByRole('dialog').getByRole('button', { name: 'Draw the pages' }).click();
    await page.getByRole('group', { name: 'Timer' }).getByRole('link', { name: 'Draw the pages' }).waitFor();

    await page.keyboard.press('[');
    await page.getByRole('button', { name: 'Menu of' }).click();
    await page.getByRole('link', { name: 'Appearance' }).waitFor();
    await check(page, `${theme} collapsed menu`);
    await page.keyboard.press('Escape');
    await page.keyboard.press('[');
  }

  await page.goto(`${address}/app/account/appearance`);
  const saved = page.waitForResponse((answer) => answer.request().method() === 'PUT');
  await page.getByRole('radio', { name: /^Same as/ }).check();
  await saved;
  for (const colorScheme of ['light', 'dark']) {
    await page.emulateMedia({ colorScheme });
    await page.reload();
    assert.equal(await page.locator('html').getAttribute('data-theme'), colorScheme, 'the page ignores the device');
  }
  assert.equal(wrong.length, 0, 'some pages are hard to use');
  assert.deepEqual(problems, [], 'the browser reported errors');
  console.log(`OK: ${paths.length} pages, the search, and the menu are readable in both themes, on a computer and on a phone`);
} catch (error) {
  console.error(wrong.join('\n'));
  console.error('The browser reported:', problems);
  throw error;
} finally {
  await browser.close();
}
