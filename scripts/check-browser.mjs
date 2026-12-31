// Uses a running installation with a real browser, as a team would: signs in and out, replaces a
// forgotten password, invites someone, registers clients and a project, and changes and removes that
// person's access. It also acts as the authenticator app. A Mailpit mailbox receives the e-mails.
// check-browser.mjs <address of the agency> <e-mail> <password> <address of Mailpit>
import assert from 'node:assert/strict';
import { appCode, setUpTwoFactor, signIn as signInAs, startBrowser } from './browser.mjs';

const [address, email, password, mailbox] = process.argv.slice(2);
const browser = await startBrowser();
const { problems } = browser;
const open = (url = address) => browser.open(url);
const signIn = (page, secret, person = email) => signInAs(page, person, secret);

async function useRecoveryCode(page, code) {
  await page.getByRole('button', { name: 'I do not have the app' }).click();
  await page.getByLabel('Recovery code').fill(code);
  await page.getByRole('button', { name: 'Verify' }).click();
}

/** Presses something in the menu of the person, such as 'Sign out'. */
async function inPersonMenu(page, role, name) {
  await page.getByRole('button', { name: 'Menu of' }).click();
  await page.getByRole(role, { name }).click();
}

/** Opens a section of the settings, or of the account. */
async function openSection(page, area, section) {
  if (area === 'My account') await inPersonMenu(page, 'link', area);
  else await page.getByRole('link', { name: area }).click();
  await page.getByRole('link', { name: section, exact: true }).click();
}

// Waits for the newest e-mail with a link to a person and returns its address.
async function linkSentTo(person) {
  for (let attempt = 0; attempt < 40; attempt++) {
    const found = await (await fetch(`${mailbox}/api/v1/search?query=${encodeURIComponent(`to:${person}`)}`)).json();
    // The newest one comes first. A warning, such as the one about the second factor, has no link.
    for (const message of found.messages) {
      const { Text } = await (await fetch(`${mailbox}/api/v1/message/${message.ID}`)).json();
      const link = Text.match(/http\S+#\S+/);
      if (link) return link[0];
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

  await openSection(desk, 'My account', 'My sessions');
  await desk.getByRole('button', { name: 'End the session on' }).click();
  await desk.getByRole('button', { name: 'End the session on' }).waitFor({ state: 'detached' });
  await inPersonMenu(phone, 'link', 'My account');
  await phone.getByRole('button', { name: 'Sign in' }).waitFor();
  console.log('OK: an ended session stops at once');

  await inPersonMenu(desk, 'button', 'Sign out');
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

  // The server writes an upload to a temporary file, and the disk of its container is read-only.
  await openSection(reader, 'Settings', 'Brand');
  await reader.locator('input[type=file]').setInputFiles({ name: 'logo.png', mimeType: 'image/png', buffer: await reader.screenshot() });
  await reader.getByRole('button', { name: 'Save', exact: true }).click();
  await reader.getByText('The brand was saved').waitFor();
  console.log('OK: the agency sends its symbol');

  const guest = `guest.${email}`;
  await reader.getByRole('link', { name: 'Team', exact: true }).click();
  await reader.getByRole('link', { name: 'Invite someone' }).click();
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
  assert.equal(await newcomer.getByRole('link', { name: 'Settings' }).count(), 0);
  console.log('OK: an invited person joins the team');

  for (const name of ['Acme', 'Bakery']) {
    await reader.getByRole('link', { name: 'Clients', exact: true }).click();
    await reader.getByRole('link', { name: 'New client' }).click();
    await reader.getByLabel('Name', { exact: true }).fill(name);
    await reader.getByLabel('Country').selectOption({ label: 'Brazil' });
    await reader.getByLabel('Tax document').fill('11.222.333/0001-81');
    await reader.getByRole('button', { name: 'Create the client' }).click();
    await reader.getByText('The client was created').waitFor();
    await reader.getByRole('link', { name: 'New contact' }).click();
    await reader.getByLabel('Name', { exact: true }).fill(`Contact of ${name}`);
    await reader.getByRole('button', { name: 'Create the contact' }).click();
    await reader.getByText('The contact was saved').waitFor();
  }
  const bakery = reader.url();
  await reader.getByRole('link', { name: 'Back to the clients' }).click();
  await reader.getByRole('link', { name: 'Acme' }).click();
  await reader.getByRole('button', { name: 'Change', exact: true }).click();
  await reader.getByRole('checkbox', { name: 'Guest' }).check();
  await reader.getByRole('button', { name: 'Save', exact: true }).click();
  await reader.getByText('The change is already in effect').waitFor();
  await newcomer.getByRole('link', { name: 'Clients', exact: true }).click();
  await newcomer.getByRole('link', { name: 'Acme' }).click();
  await newcomer.getByRole('heading', { name: 'Acme' }).waitFor(); // The list has a link to the contacts too.
  await newcomer.getByRole('navigation').getByRole('link', { name: 'Contacts' }).click();
  await newcomer.locator('ul').getByText('Contact of Acme', { exact: true }).waitFor();
  await newcomer.getByRole('link', { name: 'Back to the clients' }).click();
  await newcomer.getByRole('link', { name: 'Acme' }).waitFor();
  assert.equal(await newcomer.getByRole('link', { name: 'Bakery' }).count(), 0, 'the list shows a client of someone else');
  // A page of its own, whose expected 404 is not one of the problems.
  const probe = await newcomer.context().newPage();
  assert.equal((await probe.goto(bakery)).status(), 404, 'the address of a client of someone else works');
  console.log('OK: someone with limited access sees only their clients, also by the address');

  await openSection(reader, 'Settings', 'Client portal');
  await reader.getByRole('switch', { name: 'Brand' }).click();
  await reader.getByText('This area can appear in the portal').waitFor();
  const contact = `contact.${email}`;
  await reader.goto(bakery);
  await reader.getByRole('button', { name: 'Invite to the portal' }).click();
  await reader.getByRole('dialog').getByLabel('E-mail').fill(contact);
  await reader.getByRole('button', { name: 'Send invitation' }).click();
  await reader.getByText('The invitation was sent').waitFor();
  const visitor = await open(await linkSentTo(contact));
  await visitor.getByLabel('Password', { exact: true }).fill('the password of the contact');
  await visitor.getByRole('button', { name: 'Create password and sign in' }).click();
  await visitor.getByRole('heading', { name: 'Hello, Contact' }).waitFor();
  await visitor.getByRole('link', { name: 'Brand', exact: true }).click();
  await visitor.getByRole('heading', { name: 'Brand of Bakery' }).waitFor();
  await visitor.goto(new URL('/portal/notices', visitor.url()).href);
  await visitor.getByText('No notices yet').waitFor();
  const stranger = await visitor.context().newPage();
  await stranger.goto(bakery); // The team has a door of its own.
  await stranger.getByRole('heading', { name: /^Sign in/ }).waitFor();
  assert.ok(new URL(stranger.url()).pathname.startsWith('/auth/agency/'), 'a contact of a client is inside the pages of the team');
  console.log('OK: a contact enters the portal by invitation, sees the brand of their client, and nothing of the team');

  await reader.getByRole('link', { name: 'Projects', exact: true }).first().click();
  await reader.getByRole('link', { name: 'New project' }).first().click();
  await reader.getByLabel('Name', { exact: true }).fill('New website');
  await reader.getByLabel('Client', { exact: true }).selectOption({ label: 'Acme' });
  await reader.getByRole('button', { name: 'Team', exact: false }).click();
  await reader.getByRole('searchbox').fill('team member');
  await reader.getByRole('checkbox', { name: 'Guest' }).check();
  await reader.keyboard.press('Escape');
  await reader.getByLabel('Tags', { exact: true }).fill('Web');
  // Typed key by key, because fill ignores the limits of a field.
  await reader.getByLabel('Description').pressSequentially('What the client asked for.');
  await reader.getByRole('button', { name: 'Create the project' }).click();
  await reader.getByText('The project was created').waitFor();
  await reader.getByText('What the client asked for.').waitFor();
  const project = reader.url();
  await reader.getByRole('link', { name: 'Projects', exact: true }).click();
  await reader.getByRole('link', { name: 'New website' }).waitFor();
  assert.equal((await probe.goto(project)).status(), 404, 'someone whose role lacks projects opens one');
  console.log('OK: projects are there from the start, and the first one keeps what was typed');

  await reader.keyboard.press('Control+k');
  await reader.getByRole('combobox').fill('website');
  await reader.getByRole('option', { name: 'New website' }).waitFor();
  await reader.keyboard.press('Enter');
  await reader.waitForURL(project);
  await newcomer.keyboard.press('Control+k');
  await newcomer.getByRole('combobox').fill('bakery');
  await newcomer.getByText('Nothing found').waitFor();
  await newcomer.keyboard.press('Escape');
  console.log('OK: the search opens what it finds, and hides the clients of others');

  await openSection(reader, 'Settings', 'Roles');
  await reader.getByRole('link', { name: 'New role' }).click();
  await reader.getByLabel('Name').fill('Coordinator');
  await reader.getByLabel('Clients that new people').selectOption({ label: 'Every client' });
  await reader.getByLabel("Manage the team and its access").check();
  await reader.getByRole('button', { name: 'Save', exact: true }).click();
  await reader.getByText('The role was saved').waitFor();
  await reader.getByRole('link', { name: 'Team', exact: true }).click();
  await reader.getByRole('link', { name: 'Guest', exact: true }).click();
  await reader.getByRole('link', { name: 'Access', exact: true }).click();
  await reader.getByLabel('Role').selectOption({ label: 'Coordinator' });
  await reader.getByRole('button', { name: 'Save the access' }).click();
  await reader.getByText('The access changed').waitFor();
  await inPersonMenu(newcomer, 'link', 'My account');
  await setUpTwoFactor(newcomer);
  await newcomer.getByRole('link', { name: 'Team', exact: true }).click();
  await newcomer.getByText(guest).first().waitFor();
  await newcomer.locator('tbody').getByRole('link', { name: /^(?!Guest)/ }).first().click();
  await newcomer.getByRole('link', { name: 'Access', exact: true }).click();
  await newcomer.getByText('What the role Owner allows').waitFor();
  assert.equal(await newcomer.getByRole('button', { name: 'Remove from the team' }).count(), 0, 'a coordinator can change an owner');
  console.log('OK: a new role works at once, and nobody reaches an owner');

  await reader.getByRole('link', { name: 'Team', exact: true }).click();
  await reader.getByRole('switch', { name: 'Guest may sign in' }).click();
  await reader.getByRole('dialog').getByRole('button', { name: 'Deactivate' }).click();
  await reader.getByText('Guest', { exact: true }).waitFor({ state: 'detached' }); // The list starts with who is active.
  await inPersonMenu(newcomer, 'link', 'My account');
  await newcomer.getByRole('button', { name: 'Sign in' }).waitFor();
  console.log('OK: whoever is turned off is out at once');

  await reader.goto(`${new URL(reader.url()).origin}/app/team?status=suspended`);
  await reader.getByRole('link', { name: 'Guest', exact: true }).click();
  await reader.getByRole('link', { name: 'Access', exact: true }).click();
  await reader.getByRole('button', { name: 'Remove from the team' }).click();
  await reader.getByRole('dialog').getByRole('button', { name: 'Remove from the team' }).click();
  await reader.getByText('The person left the team').waitFor();
  console.log('OK: a person leaves the team for good');

  assert.deepEqual(problems, [], 'the browser reported errors');
} catch (error) {
  console.error('The browser reported:', problems);
  throw error;
} finally {
  await browser.close();
}
