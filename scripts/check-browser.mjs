// Uses a running installation with a real browser, as a team would: signs in and out, replaces a
// forgotten password, invites someone, registers clients, and changes and removes that person's
// access. It also acts as the authenticator app. A Mailpit mailbox receives the e-mails.
// check-browser.mjs <address of the agency> <e-mail> <password> <address of Mailpit>
// It uses the installed Chrome, or the browser at CHROME_PATH. The agency must be in English.
import assert from 'node:assert/strict';
import { createHmac } from 'node:crypto';
import { chromium } from 'playwright-core';

const [address, email, password, mailbox] = process.argv.slice(2);
const executablePath = process.env.CHROME_PATH;
const browser = await chromium.launch(executablePath ? { executablePath } : { channel: 'chrome' });
const problems = [];

async function open(url = address) {
  const page = await (await browser.newContext()).newPage();
  page.setDefaultTimeout(10_000);
  // Includes everything that the Content Security Policy blocks.
  page.on('console', (message) => message.type() === 'error' && problems.push(message.text()));
  page.on('pageerror', (error) => problems.push(String(error)));
  await page.goto(url);
  return page;
}

async function signIn(page, secret, person = email) {
  await page.getByLabel('E-mail').fill(person);
  await page.getByLabel('Password').fill(secret);
  await page.getByRole('button', { name: 'Sign in' }).click();
}

// What an authenticator app shows some 30-second steps from now (RFC 6238).
function appCode(secret, steps = 0) {
  const bits = [...secret].map((letter) => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(letter).toString(2).padStart(5, '0')).join('');
  const key = Buffer.from(bits.match(/.{8}/g).map((byte) => parseInt(byte, 2)));
  const step = Buffer.alloc(8);
  step.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000) + steps));
  const sum = createHmac('sha1', key).update(step).digest();
  const number = sum.readUInt32BE(sum.at(-1) & 0x0f) & 0x7fffffff;
  return String(number % 1_000_000).padStart(6, '0');
}

// Turns on the second factor of whoever has just signed in. Returns the key and the recovery codes.
async function setUpTwoFactor(page) {
  await page.getByRole('img', { name: 'QR code for the authenticator app' }).waitFor();
  const secret = new URL(await page.locator('a[href^="otpauth:"]').getAttribute('href')).searchParams.get('secret');
  await page.getByLabel('Code from the app').fill(appCode(secret));
  await page.getByRole('button', { name: 'Turn on' }).click();
  await page.getByRole('heading', { name: 'Recovery codes' }).waitFor();
  const recoveryCodes = await page.getByRole('listitem').allTextContents();
  await page.getByRole('button', { name: 'I saved the codes' }).click();
  return { secret, recoveryCodes };
}

async function useRecoveryCode(page, code) {
  await page.getByRole('button', { name: 'I do not have the app' }).click();
  await page.getByLabel('Recovery code').fill(code);
  await page.getByRole('button', { name: 'Verify' }).click();
}

// Waits for the e-mail to a person and returns the address of its link.
async function linkSentTo(person) {
  for (let attempt = 0; attempt < 40; attempt++) {
    const found = await (await fetch(`${mailbox}/api/v1/search?query=${encodeURIComponent(`to:${person}`)}`)).json();
    if (found.messages.length > 0) {
      const { Text } = await (await fetch(`${mailbox}/api/v1/message/${found.messages[0].ID}`)).json();
      return Text.match(/http\S+#\S+/)[0];
    }
    await new Promise((resolve) => setTimeout(resolve, 500));
  }
  throw new Error(`No e-mail to ${person} arrived`);
}

try {
  const desk = await open();
  await signIn(desk, 'not the password');
  await desk.getByRole('alert').getByText('The e-mail or the password is wrong').waitFor();
  await signIn(desk, password);
  const { secret, recoveryCodes } = await setUpTwoFactor(desk);
  await desk.getByRole('heading', { name: 'Home' }).waitFor();
  console.log('OK: a wrong password is refused, and the right one leads to the second factor');

  const phone = await open();
  await signIn(phone, password);
  await phone.getByLabel('Code from the app').fill('000000');
  await phone.getByRole('button', { name: 'Verify' }).click();
  await phone.getByText('This code is wrong').waitFor();
  await phone.getByLabel('Code from the app').fill(appCode(secret, 1));
  await phone.getByRole('button', { name: 'Verify' }).click();
  await phone.getByRole('heading', { name: 'Home' }).waitFor();
  console.log('OK: the authenticator app lets a second device in');

  await desk.getByRole('link', { name: 'My sessions' }).click();
  await desk.getByRole('button', { name: 'End the session on' }).click();
  await desk.getByRole('button', { name: 'End the session on' }).waitFor({ state: 'detached' });
  await phone.getByRole('link', { name: 'My sessions' }).click();
  await phone.getByRole('button', { name: 'Sign in' }).waitFor();
  console.log('OK: an ended session stops at once');

  await desk.getByRole('button', { name: 'Sign out' }).click();
  await desk.getByRole('button', { name: 'Sign in' }).waitFor();
  await desk.goBack();
  await desk.getByRole('button', { name: 'Sign in' }).waitFor();
  assert.equal(await desk.getByRole('heading', { name: 'My sessions' }).count(), 0);
  console.log('OK: signing out works, and the back button shows nothing');

  const forgetful = await open();
  await forgetful.getByRole('link', { name: 'Forgot your password?' }).click();
  // The page before has a field with the same name.
  await forgetful.getByRole('heading', { name: 'Forgot your password?' }).waitFor();
  await forgetful.getByLabel('E-mail').fill(email);
  await forgetful.getByRole('button', { name: 'Send the link' }).click();
  await forgetful.getByText('a link is on its way').waitFor();
  const resetLink = await linkSentTo(email);
  const reader = await open(resetLink);
  await reader.getByLabel('Password', { exact: true }).fill('a new long password');
  assert.equal(reader.url(), resetLink.split('#')[0], 'the address bar still shows the token');
  await reader.getByRole('button', { name: 'Save the password' }).click();
  await reader.getByText('Your new password is ready').waitFor();
  await signIn(reader, 'a new long password');
  await useRecoveryCode(reader, recoveryCodes[0]);
  await reader.getByRole('heading', { name: 'Home' }).waitFor();
  await (await open(resetLink)).getByRole('heading', { name: 'This link no longer works' }).waitFor();
  console.log('OK: a forgotten password is replaced, and the link works once');

  const guest = `guest.${email}`;
  await reader.getByRole('link', { name: 'Invitations' }).click();
  await reader.getByLabel('E-mail').fill(guest);
  await reader.getByLabel('Role').selectOption({ label: 'Team member' });
  await reader.getByRole('button', { name: 'Invite', exact: true }).click();
  await reader.getByText(guest).waitFor();
  const newcomer = await open(await linkSentTo(guest));
  await newcomer.getByLabel('Your name').fill('Guest');
  await newcomer.getByLabel('Password', { exact: true }).fill('the password of the guest');
  await newcomer.getByRole('button', { name: 'Join the team' }).click();
  await newcomer.getByText('You are on the team').waitFor();
  await signIn(newcomer, 'the password of the guest', guest);
  await newcomer.getByRole('heading', { name: 'Home' }).waitFor();
  assert.equal(await newcomer.getByRole('link', { name: 'Team', exact: true }).count(), 0);
  console.log('OK: an invited person joins the team');

  for (const name of ['Acme', 'Bakery']) {
    await reader.getByRole('link', { name: 'Clients', exact: true }).click();
    await reader.getByRole('link', { name: 'New client' }).click();
    await reader.getByLabel('Name', { exact: true }).fill(name);
    await reader.getByLabel('Country').selectOption({ label: 'Brazil' });
    await reader.getByLabel('Tax document').fill('11.222.333/0001-81');
    await reader.getByRole('button', { name: 'Save the client' }).click();
    await reader.getByText('The client was created').waitFor();
    await reader.getByRole('link', { name: 'New contact' }).click();
    await reader.getByLabel('Name', { exact: true }).fill(`Contact of ${name}`);
    await reader.getByRole('button', { name: 'Save the contact' }).click();
    await reader.getByText('The contact was saved').waitFor();
  }
  const bakery = reader.url();
  await reader.getByRole('link', { name: 'Back to the clients' }).click();
  await reader.getByRole('link', { name: 'Acme' }).click();
  await reader.getByLabel('Guest').check();
  await reader.getByRole('button', { name: 'Save who works with it' }).click();
  await reader.getByText('The change is already in effect').waitFor();
  await newcomer.getByRole('link', { name: 'Clients', exact: true }).click();
  await newcomer.getByRole('link', { name: 'Acme' }).click();
  await newcomer.getByText('Contact of Acme').waitFor();
  await newcomer.getByRole('link', { name: 'Back to the clients' }).click();
  await newcomer.getByRole('link', { name: 'Acme' }).waitFor();
  assert.equal(await newcomer.getByRole('link', { name: 'Bakery' }).count(), 0, 'the list shows a client of someone else');
  // A page of its own, whose expected 404 is not one of the problems.
  const probe = await newcomer.context().newPage();
  assert.equal((await probe.goto(bakery)).status(), 404, 'the address of a client of someone else works');
  console.log('OK: someone with limited access sees only their clients, also by the address');

  await reader.getByRole('link', { name: 'Roles' }).click();
  await reader.getByRole('link', { name: 'New role' }).click();
  await reader.getByLabel('Name').fill('Coordinator');
  await reader.getByLabel('Clients that new people').selectOption({ label: 'Every client' });
  await reader.getByLabel("Manage the team and its access").check();
  await reader.getByRole('button', { name: 'Save the role' }).click();
  await reader.getByText('The role was saved').waitFor();
  await reader.getByRole('link', { name: 'Team', exact: true }).click();
  await reader.getByRole('link', { name: 'Change the access of Guest' }).click();
  await reader.getByLabel('Role').selectOption({ label: 'Coordinator' });
  await reader.getByRole('button', { name: 'Save the access' }).click();
  await reader.getByText('The access changed').waitFor();
  await newcomer.getByRole('link', { name: 'My sessions' }).click();
  await setUpTwoFactor(newcomer);
  await newcomer.getByRole('link', { name: 'Team', exact: true }).click();
  await newcomer.getByText(guest).first().waitFor();
  assert.equal(await newcomer.getByRole('link', { name: 'Change the access of' }).count(), 0, 'a coordinator can change an owner');
  console.log('OK: a new role works at once, and nobody reaches an owner');

  await reader.getByRole('link', { name: 'Team', exact: true }).click();
  await reader.getByRole('link', { name: 'Change the access of Guest' }).click();
  await reader.getByRole('button', { name: 'Remove from the team' }).click();
  await reader.getByRole('dialog').getByRole('button', { name: 'Remove from the team' }).click();
  await reader.getByText('The person left the team').waitFor();
  await newcomer.getByRole('link', { name: 'My sessions' }).click();
  await newcomer.getByRole('button', { name: 'Sign in' }).waitFor();
  console.log('OK: whoever is removed is out at once');

  assert.deepEqual(problems, [], 'the browser reported errors');
} finally {
  await browser.close();
}
