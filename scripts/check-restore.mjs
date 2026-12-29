// Uses an installation with HTTPS before and after its server is lost, and after its master key changes
// (scripts/check-install.sh). The installation has the vault of accounts on.
// check-restore.mjs before|after|rotated <address of the agency> <e-mail> <password> <file> [version]
// The file carries the key of the authenticator app from one run to the other.
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { appCode, setUpTwoFactor, signIn, startBrowser } from './browser.mjs';

const [moment, address, email, password, file, version] = process.argv.slice(2);
// An invented password, which has to come back from the backup and to survive a new master key.
const KEPT = 'example-Backup-41-restore';

/** Opens the password that the vault keeps for Acme, and checks that it is the one that went in. */
async function seeThePassword(page) {
  await page.getByRole('link', { name: 'Clients', exact: true }).click();
  await page.getByRole('link', { name: 'Acme' }).click();
  // The tab says how many accounts the client has.
  await page.getByRole('link', { name: /^Accounts/ }).click();
  await page.getByRole('button', { name: 'See the password of Hosting' }).click();
  await page.getByText(KEPT, { exact: true }).waitFor();
}
// curl already checked the certificate, whose authority Chrome does not know.
const browser = await startBrowser({ ignoreHTTPSErrors: true });

try {
  const page = await browser.open(address);
  const footer = await page.getByText('Core MKT', { exact: false }).last().textContent();
  assert.ok(!version || footer.trim() === `Core MKT ${version}`, `the footer says ${footer}`);
  await signIn(page, email, password);

  if (moment === 'before') {
    const { secret } = await setUpTwoFactor(page);
    await page.getByRole('link', { name: 'Clients', exact: true }).click();
    await page.getByRole('link', { name: 'New client' }).click();
    await page.getByLabel('Name', { exact: true }).fill('Acme');
    await page.getByRole('button', { name: 'Create the client' }).click();
    await page.getByText('The client was created').waitFor();
    await page.getByRole('link', { name: /^Accounts/ }).click();
    await page.getByRole('link', { name: 'New account' }).first().click();
    await page.getByLabel('Name', { exact: true }).fill('Hosting');
    await page.getByLabel('Password', { exact: true }).fill(KEPT);
    await page.getByRole('button', { name: 'Keep the account' }).click();
    await page.getByText('The account was saved.').waitFor();
    writeFileSync(file, secret);
    console.log('OK: signed in over HTTPS, turned on the second factor, registered a client, and kept a password in the vault');
  } else {
    // A code works once, and the one before this run may be only some seconds old: wait for the next ones.
    if (moment === 'rotated') await new Promise((resolve) => setTimeout(resolve, 61_000));
    // The next code, because the current one may have been used before the backup.
    await page.getByLabel('Code from the app').fill(appCode(readFileSync(file, 'utf8'), 1));
    await page.getByRole('button', { name: 'Verify' }).click();
    await seeThePassword(page);
    console.log(
      moment === 'rotated'
        ? 'OK: with the new master key alone, the same authenticator app and the password of the vault still open'
        : 'OK: the same password and authenticator app open the restored system, and the client and the password of the vault are there',
    );
  }
  assert.deepEqual(browser.problems, [], 'the browser reported errors');
} catch (error) {
  console.error('The browser reported:', browser.problems);
  throw error;
} finally {
  await browser.close();
}
