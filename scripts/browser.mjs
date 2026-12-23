// What the checks with a real browser share. They use the installed Chrome, or the browser at CHROME_PATH.
// The agency must be in English.
import { createHmac } from 'node:crypto';
import { chromium } from 'playwright-core';

export async function startBrowser(options = {}) {
  const executablePath = process.env.CHROME_PATH;
  const browser = await chromium.launch(executablePath ? { executablePath } : { channel: 'chrome' });
  const problems = [];

  return {
    /** What went wrong in the pages, including everything that the Content Security Policy blocks. */
    problems,
    close: () => browser.close(),
    /** Opens an address as a device that was never there. */
    async open(url) {
      const page = await (await browser.newContext(options)).newPage();
      page.setDefaultTimeout(10_000);
      page.on('console', (message) => message.type() === 'error' && problems.push(message.text()));
      page.on('pageerror', (error) => problems.push(String(error)));
      await page.goto(url);
      return page;
    },
  };
}

export async function signIn(page, email, password) {
  await page.getByLabel('E-mail').fill(email);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
}

/** What an authenticator app shows some 30-second steps from now (RFC 6238). */
export function appCode(secret, steps = 0) {
  const bits = [...secret].map((letter) => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(letter).toString(2).padStart(5, '0')).join('');
  const key = Buffer.from(bits.match(/.{8}/g).map((byte) => parseInt(byte, 2)));
  const step = Buffer.alloc(8);
  step.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000) + steps));
  const sum = createHmac('sha1', key).update(step).digest();
  const number = sum.readUInt32BE(sum.at(-1) & 0x0f) & 0x7fffffff;
  return String(number % 1_000_000).padStart(6, '0');
}

/** Turns on the second factor of whoever has just signed in. Returns the key and the recovery codes. */
export async function setUpTwoFactor(page) {
  await page.getByRole('img', { name: 'QR code for the authenticator app' }).waitFor();
  const secret = new URL(await page.locator('a[href^="otpauth:"]').getAttribute('href')).searchParams.get('secret');
  await page.getByLabel('Code from the app').fill(appCode(secret));
  await page.getByRole('button', { name: 'Turn on' }).click();
  await page.getByRole('heading', { name: 'Recovery codes' }).waitFor();
  const recoveryCodes = await page.getByRole('listitem').allTextContents();
  await page.getByRole('button', { name: 'I saved the codes' }).click();
  return { secret, recoveryCodes };
}
