// Signs in and out of a running installation with a real browser, as a team member would:
// check-browser.mjs <address of the agency> <e-mail> <password>
// It uses the installed Chrome, or the browser at CHROME_PATH. The agency must be in English.
import assert from 'node:assert/strict';
import { chromium } from 'playwright-core';

const [address, email, password] = process.argv.slice(2);
const executablePath = process.env.CHROME_PATH;
const browser = await chromium.launch(executablePath ? { executablePath } : { channel: 'chrome' });
const problems = [];

async function open() {
  const page = await (await browser.newContext()).newPage();
  page.setDefaultTimeout(10_000);
  // Includes everything that the Content Security Policy blocks.
  page.on('console', (message) => message.type() === 'error' && problems.push(message.text()));
  page.on('pageerror', (error) => problems.push(String(error)));
  await page.goto(address);
  return page;
}

async function signIn(page, secret) {
  await page.getByLabel('E-mail').fill(email);
  await page.getByLabel('Password').fill(secret);
  await page.getByRole('button', { name: 'Sign in' }).click();
}

try {
  const desk = await open();
  await signIn(desk, 'not the password');
  await desk.getByRole('alert').getByText('The e-mail or the password is wrong').waitFor();
  await signIn(desk, password);
  await desk.getByRole('heading', { name: 'Home' }).waitFor();
  console.log('OK: a wrong password is refused, and the right one signs in');

  const phone = await open();
  await signIn(phone, password);
  await phone.getByRole('heading', { name: 'Home' }).waitFor();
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

  assert.deepEqual(problems, [], 'the browser reported errors');
} finally {
  await browser.close();
}
