// Uses an installation with HTTPS before and after its server is lost (scripts/check-install.sh).
// check-restore.mjs before|after <address of the agency> <e-mail> <password> <file> [commit]
// The file carries the key of the authenticator app from one run to the other.
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { appCode, setUpTwoFactor, signIn, startBrowser } from './browser.mjs';

const [moment, address, email, password, file, commit] = process.argv.slice(2);
// curl already checked the certificate, whose authority Chrome does not know.
const browser = await startBrowser({ ignoreHTTPSErrors: true });

try {
  const page = await browser.open(address);
  const source = await page.getByRole('link', { name: 'Source code' }).getAttribute('href');
  assert.ok(!commit || source.endsWith(`/tree/${commit}`), `the source code link goes to ${source}`);
  await signIn(page, email, password);

  if (moment === 'before') {
    const { secret } = await setUpTwoFactor(page);
    await page.getByRole('link', { name: 'Clients', exact: true }).click();
    await page.getByRole('link', { name: 'New client' }).click();
    await page.getByLabel('Name', { exact: true }).fill('Acme');
    await page.getByRole('button', { name: 'Save the client' }).click();
    await page.getByText('The client was created').waitFor();
    writeFileSync(file, secret);
    console.log('OK: signed in over HTTPS, turned on the second factor, and registered a client');
  } else {
    // The next code, because the current one may have been used before the backup.
    await page.getByLabel('Code from the app').fill(appCode(readFileSync(file, 'utf8'), 1));
    await page.getByRole('button', { name: 'Verify' }).click();
    await page.getByRole('link', { name: 'Clients', exact: true }).click();
    await page.getByRole('link', { name: 'Acme' }).waitFor();
    console.log('OK: the same password and authenticator app open the restored system, and the client is there');
  }
  assert.deepEqual(browser.problems, [], 'the browser reported errors');
} catch (error) {
  console.error('The browser reported:', browser.problems);
  throw error;
} finally {
  await browser.close();
}
