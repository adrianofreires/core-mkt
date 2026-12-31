# Installing Core MKT on a server

*[Em português](./install.pt-BR.md)*

This guide takes a clean Linux server to a working installation with HTTPS and backups. It takes about 30 minutes.

## 1. Before you start

- **A server** with Ubuntu 24.04 or Debian 13, 2 processors, 4 GB of memory, and 40 GB of disk. With 2 GB of memory, add 2 GB of swap, because building the image needs up to 1.6 GB. Ports 80 and 443 must be open and free: no other web server on the machine. If it already has Traefik in Docker Swarm, see [the server already has Traefik](#when-the-server-already-has-traefik).
- **A domain** for the agency, such as `erp.example.com`. In the DNS, create an `A` record with the IPv4 address of the server. Create an `AAAA` record only if the server has IPv6: a wrong one breaks the certificate.
- **An SMTP account** of any provider, such as Brevo, with the sender's address or domain confirmed there. You can do this part later, but until then nobody receives invitations or recovers a password.
- **A password manager**, or another safe place outside the server, for one key.

Check the DNS from your computer. It must answer the address of the server:

```bash
nslookup erp.example.com
```

## 2. Install

Enter the server by SSH as `root` and install Git and Docker ([other ways to install Docker](https://docs.docker.com/engine/install/)):

```bash
apt update && apt install -y git curl
curl -fsSL https://get.docker.com | sh
```

Then get Core MKT and install it:

```bash
git clone https://github.com/adrianofreires/core-mkt.git /opt/core-mkt
cd /opt/core-mkt/deploy
./core-mkt install
```

It creates its own passwords, saves them in `deploy/.env`, builds the image, and starts. The end of the output is `Core MKT is running.` and the next steps.

## 3. Keep the master key somewhere else

```bash
grep VAULT_KEYS .env
```

Copy this line to the password manager now. It encrypts the second factors and the passwords of the vault of accounts in the database. **After a restore without it, nobody who has a second factor can sign in, and every password of the vault is lost.** Keep it away from the backups too: whoever has both can open those secrets.

## 4. Create the agency

```bash
./core-mkt run agency:create --name "My agency" --domain erp.example.com --owner-name "Ana" --owner-email ana@example.com --locale en --timezone America/New_York --currency USD --country US
./core-mkt run user:password --domain erp.example.com --email ana@example.com
```

The second command prints the owner's password. Open `https://erp.example.com`, sign in, and set up the second factor. The first visit takes some seconds, because the certificate is issued at that moment.

## 5. Turn on e-mail

Open the file with `nano .env` and fill in the data of your provider:

```bash
MAIL_MAILER=smtp
MAIL_HOST='smtp-relay.brevo.com'
MAIL_PORT=587
MAIL_USERNAME='the user of the provider'
MAIL_PASSWORD='the key of the provider'
MAIL_ENCRYPTION=starttls
MAIL_FROM_ADDRESS='no-reply@example.com'
MAIL_FROM_NAME='My agency'
```

Apply the change and send a test:

```bash
./core-mkt start
./core-mkt run mail:test --to you@example.com
```

If the test cannot connect, your server's company may block port 587. Ask it to open the port, or try port 2525, which Brevo and others also accept.

**Some providers rewrite the links to count clicks**, and Brevo does it in every e-mail. The links of invitations and passwords then pass through the provider and stay in its records. Each one works only once and for a limited time, but whoever enters the account of the provider can see it before that. Protect this account with a second factor and give few people access. Brevo turns the tracking off only for Enterprise accounts. With another provider, turn it off in its panel.

## 6. Turn on the daily backup

This makes a backup every day at 3:00, in the time zone of the server, and keeps the last 14:

```bash
echo '0 3 * * * root /opt/core-mkt/deploy/core-mkt backup >>/var/log/core-mkt-backup.log 2>&1' > /etc/cron.d/core-mkt
```

Make the first one now with `./core-mkt backup`. The files go to `/opt/core-mkt/deploy/backups`.

### Sending the backups to another place

**A backup that stays only on the server is lost together with it.** The system can encrypt each one and send it to any storage that speaks S3. This example uses Backblaze B2, where [the first 10 GB cost nothing](https://www.backblaze.com/cloud-storage/pricing). Choose a company other than the one of the server, and other than the one of the files.

1. Make the pair of keys:

```bash
./core-mkt run backup:key
```

   **Keep the private key in the password manager, and never on the server.** Without it nobody opens the backups, not even you. The server only has the public one, so whoever invades it cannot read the backups that already left.

2. In Backblaze, create a bucket only for the backups: private, with **Object Lock** on. Then, in its settings, choose a retention of 14 days, and the mode Governance if it asks for one: [without a period it protects nothing](https://www.backblaze.com/docs/cloud-storage-enable-and-manage-lock-features). In those days, deleting a backup takes a special permission. The mode Compliance is stronger, but nobody can change it later.
3. In the lifecycle settings of the bucket, hide the files after 30 days and delete them 1 day after that. The system never deletes a backup there: without this rule they stay, and cost, forever.
4. Create an application key with read and write access, only to this bucket. [The master key does not work with S3](https://www.backblaze.com/apidocs/introduction-to-the-s3-compatible-api).
5. Fill in the variables in `deploy/.env` and run `./core-mkt start`:

```bash
BACKUP_PUBLIC_KEY='age1...'
BACKUP_ENDPOINT='https://s3.us-west-004.backblazeb2.com'
BACKUP_BUCKET='the name of the bucket'
BACKUP_REGION=us-west-004
BACKUP_ACCESS_KEY='the keyID'
BACKUP_SECRET_KEY='the applicationKey'
BACKUP_ALERT_TO='you@example.com'
BACKUP_ALERT_LOCALE=en
```

   The region is the one in the address that Backblaze shows for the bucket.

6. Test it, and send the first one:

```bash
./core-mkt run backup:check
./core-mkt backup
./core-mkt run backup:list
```

`BACKUP_ALERT_TO` receives an e-mail when a backup fails or does not leave the server, at most once a day. **If the whole server stops, nobody sends this e-mail**, so look at the list from time to time. The files of the clients are not in these backups: they have [their own copy](#7-files).

**Then [keep the keys in two places and test that a backup comes back](./backups.md).** Without that, you only suppose that you have one.

**Never use the settings of a server in another installation**, such as one for tests: the backups of both would mix.

### Copying the backups by hand

For example, from your computer:

```bash
scp -r root@erp.example.com:/opt/core-mkt/deploy/backups ./core-mkt-backups
```

These files hold the data of your clients and are not encrypted, so choose a place that encrypts them. Try a restore on another server before you need it.

## 7. Files

The files of clients, projects, and tasks stay outside the server, in a storage that speaks S3. Any one works. This example uses Cloudflare R2, where [the first 10 GB cost nothing](https://developers.cloudflare.com/r2/pricing/). Without a storage, people can only add links.

1. In R2, create a bucket only for Core MKT. Never make it public.
2. Create an API token with the permission **Object Read & Write**, only for this bucket. Save its two keys in the password manager.
3. In the settings of the bucket, add this CORS policy, with the address of each agency. Without it, the browser cannot send files:

```json
[
  {
    "AllowedOrigins": ["https://erp.example.com"],
    "AllowedMethods": ["PUT"],
    "AllowedHeaders": ["Content-Type"],
    "MaxAgeSeconds": 3600
  }
]
```

4. Fill in the variables in `deploy/.env` and run `./core-mkt start`:

```bash
STORAGE_ENDPOINT='https://<account>.r2.cloudflarestorage.com'
STORAGE_BUCKET='core-mkt'
STORAGE_REGION=auto
STORAGE_ACCESS_KEY='the access key ID'
STORAGE_SECRET_KEY='the secret access key'
```

5. Test it. The command says what is wrong:

```bash
./core-mkt run storage:check --origin https://erp.example.com
```

**The backup of the database does not have the files.** For a copy of them, create another bucket, better in another company, and fill in the same five variables with `STORAGE_COPY_` in place of `STORAGE_`. Each new file goes there too, within the hour. If the main storage loses files, `./core-mkt run files:check --restore` brings them back.

**Never use the bucket of a server in another installation**, such as one for tests: it would delete the files that people deleted there, although the first one still needs them. Someone who deletes a file can bring it back for 30 days, and only then does it leave both buckets. So a backup older than 30 days may name files that no longer exist.

Each agency has 10 GB, until you change `STORAGE_QUOTA_GB`. `0` takes the limit away.

### The antivirus

Without it, only images enter (PNG, JPG, WebP, and GIF), and the system opens each one to check it. With ClamAV, documents, videos, and the other types enter too. It takes 1 GB of memory, and up to 3 GB for a moment each time that its list of viruses changes. **Do not turn it on with less than 4 GB free**: without memory, the server may stop the database.

To turn it on, fill in these two lines in `deploy/.env` and run `./core-mkt start`:

```bash
COMPOSE_PROFILES=antivirus
CLAMAV_ADDRESS=clamav:3310
```

It takes some minutes to be ready, and until then the files wait. The list of viruses changes by itself, usually every day. `storage:check` fails when it is more than 7 days old, and the lines of `freshclam` in the log of the service `clamav` say why. No antivirus finds everything: it does not replace the care with files from strangers.

## When the server already has Traefik

If you manage the server with Portainer, use the [guide for Portainer](./install-portainer.md) instead. This section is for whoever prefers the terminal, when Traefik v3 in Docker Swarm already takes ports 80 and 443. The server must be a manager of the swarm. Follow the same guide, with another command in step 2:

```bash
git clone https://github.com/adrianofreires/core-mkt.git /opt/core-mkt
cd /opt/core-mkt/deploy
./core-mkt install --traefik-network network_swarm_public --domain erp.example.com
```

- `--traefik-network` is the network between Traefik and your other systems. `docker network ls --filter driver=overlay` lists the networks.
- Add `--traefik-resolver` if the certificate resolver of your Traefik is not called `letsencryptresolver`, and `--traefik-entrypoint` if its HTTPS entry is not `websecure`. Both names are in the labels of your other systems.

What is different from the rest of this guide:

- **Traefik gets the certificate**, and needs to know each domain. Before you create another agency, add its domain to `DOMAINS` in `deploy/.env`, after a comma, and run `./core-mkt start`. Traefik takes up to 30 seconds to notice.
- **In Portainer** you see the stack `core-mkt-edge`, which is only the door to Traefik, and the containers `core-mkt-server`. Change them only through `./core-mkt`.
- **The address of who signs a contract** arrives only when Traefik publishes its ports in `host` mode. See [the real address of who signs](./install-portainer.md#the-real-address-of-who-signs).
- **Core MKT has its own database.** It does not use the PostgreSQL that the server already has, and your other systems cannot reach it.
- Building the image takes processor and memory from your other systems for some minutes. Install and update outside busy hours, with at least 2 GB of free memory.
- When a page does not open, look at `docker service logs core-mkt-edge_proxy` and at the log of your Traefik, instead of `./core-mkt logs caddy`.

To restore on a new server, use the command of this section if that one also has Traefik, or the one of step 2 if it is clean. The same backup works on both.

## Restoring a backup

On the same server, say which file:

```bash
cd /opt/core-mkt/deploy
./core-mkt restore backups/core-mkt-20260131T030000Z.dump
```

On a new server:

1. Follow step 2 of this guide.
2. In `deploy/.env`, replace the line `VAULT_KEYS` with the one that you kept, and fill in the data of the e-mail and of the storage again.
3. Copy the backup to the server and run `./core-mkt restore <file>`. If it is in the storage of the backups, fill in the `BACKUP_*` lines and bring it with `./core-mkt run backup:list` and `./core-mkt fetch <name>`, which asks for the private key.
4. Point the DNS of the domain to the new server.

The restore first checks the file and the master key, and changes nothing if something is wrong. It saves what was there before, and everyone has to sign in again. Use the same version of Core MKT that made the backup, or a newer one.

### When the master key is lost

The passwords of the vault of accounts are gone: write each one again. The rest of the backup works.

Restore with `./core-mkt restore <file> --lost-key`. Then, for each person who has a second factor, run this, and they set up another one at the next sign-in:

```bash
./core-mkt run user:reset-two-factor --domain erp.example.com --email ana@example.com
```

## Changing the master key

Change it when someone who should not have it may have seen it, or when whoever took care of the server leaves. The secrets stay in the database and move to the new key.

1. Make a backup and a new key:

   ```bash
   ./core-mkt backup
   ./core-mkt run vault:key
   ```

2. In `deploy/.env`, put the new key first in `VAULT_KEYS` and keep the old one after a comma, as in `VAULT_KEYS='<new>,<old>'`. Run `./core-mkt start`. Save the new value in the password manager now, next to the old one.
3. Move the secrets:

   ```bash
   ./core-mkt run vault:rotate
   ```

   It can stop at any moment, and nothing is lost: run it again and it goes on from where it stopped.
4. Check that the database needs only the new key:

   ```bash
   ./core-mkt keys
   ```

5. Only then take the old key out of `VAULT_KEYS` and run `./core-mkt start`.

Keep the old key in the password manager while you keep backups from before the change: a restore of one of them needs it in `VAULT_KEYS`, after the new one. **A new key does not protect what already leaked.** Whoever has the old key and an old backup still opens the passwords of that backup, so change those passwords at the clients too.

## The vault of accounts

Each client can have a tab with the passwords that the agency keeps for them, encrypted with the master key. **It comes turned off, and turning it on is a decision of whoever answers for the server.**

In December 2026 the code of the vault went through a security review made by artificial intelligence, the same kind of tool that wrote it. The review found no critical or high flaw, and what it found of medium severity was fixed or reduced in the same version. **No specialized company reviewed it**, and a review like this one can miss what an experienced person would find. Turning the vault on means accepting that risk.

Before you turn it on:

- Keep the master key away from the server and from the backups, and copy the backups to a place that encrypts them. Whoever has a backup and the key opens every password.
- Turn on the e-mail. The owners get a warning when someone opens passwords 40 times in one hour, and each person gets one when their two-step verification is turned on or removed.

A role that opens passwords goes only to a person who already has two-step verification. Each person opens passwords at most 200 times in 24 hours.

To turn it on, add the line `CLIENT_VAULT=true` to `deploy/.env` and run `./core-mkt start`. Whoever controls the server and the master key can open every password, and losing the master key loses all of them.

## The client portal

The portal is where the contacts of your clients enter, with a password of their own, to see what the agency shows them. **It comes closed**, and while it is closed every address of it answers "page not found", and so does a link to approve a piece. Open it to real clients only after a company from outside reviews the security of the system and no critical or high flaw is left.

To try it before, use the test mode: only the e-mails that you list can enter. Add these lines to `deploy/.env` and run `./core-mkt start`:

```bash
CLIENT_PORTAL=test
CLIENT_PORTAL_TESTERS=test@example.com,other@example.com
```

The test e-mail has to be different from those of the team, because the same person cannot be on the team and a contact of a client. An alias of your e-mail, such as `ana+portal@example.com`, works. Then choose what clients can see in Settings, Client portal, and invite the contact on the page of the client. The invitation goes by e-mail, so the installation has to send e-mails. Whoever you take off the list leaves the portal at once. `CLIENT_PORTAL=on` opens it to everyone invited, and `off` closes it.

The portal is on the address of the agency, at `/portal`. To give it an address of its own, where nothing of the team exists, point the DNS to the server and run:

```bash
./core-mkt run agency:portal-domain --domain erp.example.com --portal clients.example.com
```

The certificate comes on its own. Behind Traefik, add the new address to `DOMAINS` in `deploy/.env` too, separated by a comma, and run `./core-mkt start`.

Contacts receive e-mails about what waits for them. Replies go to the contact e-mail of **Settings › Client portal**, so fill it in: without it, a reply goes to the sender of the installation, which maybe nobody reads.

With the vault of accounts on too, clients can send, change, and erase the passwords of their accounts in the portal, and nobody reads one back there. Turn on **Accesses** in **Settings › Client portal**. The contact needs two-step verification to send one. The security review of the vault did not cover this part, so the same rule holds: only for tests until a company from outside reviews it.

## Updating

```bash
cd /opt/core-mkt/deploy
git pull
./core-mkt update
```

It makes a backup before anything else. The system is out for some seconds while it changes versions. Also update the server itself: `apt update && apt upgrade`.

## When something goes wrong

| What you see | What to do |
|---|---|
| The browser says the connection is not secure or fails | Check that the DNS points to the server, that ports 80 and 443 are open at your server's company too, and that the agency was created with exactly this domain. The reason is in `./core-mkt logs caddy` |
| `address already in use` during the installation | Another program uses port 80 or 443, such as Apache or nginx. Stop it and run `./core-mkt start`. If it is Traefik in Docker Swarm, do not stop it: see [the server already has Traefik](#when-the-server-already-has-traefik) |
| Error 502 | The application is starting or stopped. Look at `./core-mkt logs app` |
| E-mails do not arrive | Run `mail:test` again, and look at `./core-mkt logs worker` and at the provider's own log |
| `deploy/.env` was deleted, but the database is still there | Do not stop the containers: `docker inspect core-mkt-server-app-1 core-mkt-server-postgres-1` still shows the values. Write the file again with them, in the format of another installation |
| The disk is full | Old images take space after updates: `docker image prune` removes the ones without a name. Look at the size of `deploy/backups` too |
