# Installing Core MKT with Portainer

*[Em português](./install-portainer.pt-BR.md)*

For a server that already runs Docker Swarm, Portainer, and Traefik v3. For a clean server, use the [other guide](./install.md), which needs none of them.

## 1. Before you start

- **The server** needs 1 GB of free memory and 5 GB of free disk. It downloads the image ready, and builds nothing.
- **The domain**, such as `erp.example.com`, with an `A` record in the DNS that goes to the server. In Cloudflare, leave it as "DNS only" for the first certificate.
- **Three names from your Traefik**, which are in the labels of your other stacks: the public network, the HTTPS entry point, and the certificate resolver.
- **A password manager**, or another safe place outside the server.

## 2. Create the passwords and keys

In the terminal of the server, with your domain:

```bash
docker run --rm ghcr.io/adrianofreires/core-mkt:main-operator new-env erp.example.com
```

It prints the variables of the stack. **Save all of them in the password manager now.** `VAULT_KEYS` matters the most: it encrypts the second factors and the passwords of the vault of accounts, and after a restore without it nobody who has a second factor can sign in and every password of the vault is lost.

Run this only once for each installation. The passwords go into the database on the first start, so new ones do not work with it.

## 3. Create the stack

1. In Portainer, open **Stacks**, **Add stack**, and name it `core-mkt`.
2. In **Web editor**, paste the whole [`deploy/stack.yaml`](../deploy/stack.yaml).
3. In **Environment variables**, choose **Advanced mode** and paste the variables of step 2.
4. Check `TRAEFIK_NETWORK`, `TRAEFIK_ENTRYPOINT`, and `TRAEFIK_RESOLVER`, and put your time zone in `TZ`, such as `America/New_York`.
5. Choose **Deploy the stack**.

After about a minute, the log of the service `core-mkt_operator` says `The database is ready.` The other services may restart once or twice until then.

## 4. Create the agency

In **Containers**, open the one that starts with `core-mkt_operator`, then **Console** and **Connect**. Run there:

```bash
core-mkt agency:create --name "My agency" --domain erp.example.com --owner-name "Ana" --owner-email ana@example.com --locale en --timezone America/New_York --currency USD --country US
core-mkt user:password --domain erp.example.com --email ana@example.com
```

The second command prints the owner's password. Open `https://erp.example.com`, sign in, and set up the second factor. Until then the domain answers 404.

## 5. Turn on e-mail

In the stack, open **Editor**, fill in the variables, and choose **Update the stack**. Write the values without quotes:

```bash
MAIL_MAILER=smtp
MAIL_HOST=smtp-relay.brevo.com
MAIL_PORT=587
MAIL_USERNAME=the user of the provider
MAIL_PASSWORD=the key of the provider
MAIL_ENCRYPTION=starttls
MAIL_FROM_ADDRESS=no-reply@example.com
MAIL_FROM_NAME=My agency
```

Then test in the console of `core-mkt_operator`:

```bash
core-mkt mail:test --to you@example.com
```

**Some providers rewrite the links to count clicks**, and Brevo does it in every e-mail. The links of invitations and passwords then pass through the provider and stay in its records. Each one works only once and for a limited time, but whoever enters the account of the provider can see it before that. Protect this account with a second factor and give few people access. Brevo turns the tracking off only for Enterprise accounts. With another provider, turn it off in its panel.

## 6. Files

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

4. Fill in the variables of the stack and update it:

```bash
STORAGE_ENDPOINT=https://<account>.r2.cloudflarestorage.com
STORAGE_BUCKET=core-mkt
STORAGE_REGION=auto
STORAGE_ACCESS_KEY=the access key ID
STORAGE_SECRET_KEY=the secret access key
```

5. Test it. The command says what is wrong:

```bash
core-mkt storage:check --origin https://erp.example.com
```

**The backup of the database does not have the files.** For a copy of them, create another bucket, better in another company, and fill in the same five variables with `STORAGE_COPY_` in place of `STORAGE_`. Each new file goes there too, within the hour. If the main storage loses files, `core-mkt files:check --restore` brings them back.

**Never use the bucket of a server in another installation**, such as one for tests: it would delete the files that people deleted there, although the first one still needs them. Someone who deletes a file can bring it back for 30 days, and only then does it leave both buckets. So a backup older than 30 days may name files that no longer exist.

Each agency has 10 GB, until you change `STORAGE_QUOTA_GB`. `0` takes the limit away.

### The antivirus

Without it, only images enter (PNG, JPG, WebP, and GIF), and the system opens each one to check it. With ClamAV, documents, videos, and the other types enter too. It takes 1 GB of memory, and up to 3 GB for a moment each time that its list of viruses changes. **Do not turn it on with less than 4 GB free**: without memory, the server may stop the database.

To turn it on, add these two variables to the stack and update it:

```bash
ANTIVIRUS=1
CLAMAV_ADDRESS=clamav:3310
```

It takes some minutes to be ready, and until then the files wait. The list of viruses changes by itself, usually every day. `storage:check` fails when it is more than 7 days old, and the lines of `freshclam` in the log of the service `clamav` say why. No antivirus finds everything: it does not replace the care with files from strangers.

## Backups

The `core-mkt_operator` makes one a day, after 3:00 in the time zone of `TZ`, and keeps the last 14. It also makes one before each new version changes the database. In its console, `core-mkt backup` makes one now and `core-mkt backups` lists them.

### Sending the backups to another place

**A backup that stays only on the server is lost together with it.** The system can encrypt each one and send it to any storage that speaks S3. This example uses Backblaze B2, where [the first 10 GB cost nothing](https://www.backblaze.com/cloud-storage/pricing). Choose a company other than the one of the server, and other than the one of the files.

1. Make the pair of keys, in the console of `core-mkt_operator`:

```bash
core-mkt backup:key
```

   **Keep the private key in the password manager, and never on the server.** Without it nobody opens the backups, not even you. The server only has the public one, so whoever invades it cannot read the backups that already left.

2. In Backblaze, create a bucket only for the backups: private, with **Object Lock** on. Then, in its settings, choose a retention of 14 days, and the mode Governance if it asks for one: [without a period it protects nothing](https://www.backblaze.com/docs/cloud-storage-enable-and-manage-lock-features). In those days, deleting a backup takes a special permission. The mode Compliance is stronger, but nobody can change it later.
3. In the lifecycle settings of the bucket, hide the files after 30 days and delete them 1 day after that. The system never deletes a backup there: without this rule they stay, and cost, forever.
4. Create an application key with read and write access, only to this bucket. [The master key does not work with S3](https://www.backblaze.com/apidocs/introduction-to-the-s3-compatible-api).
5. Fill in the variables of the stack and update it:

```bash
BACKUP_PUBLIC_KEY=age1...
BACKUP_ENDPOINT=https://s3.us-west-004.backblazeb2.com
BACKUP_BUCKET=the name of the bucket
BACKUP_REGION=us-west-004
BACKUP_ACCESS_KEY=the keyID
BACKUP_SECRET_KEY=the applicationKey
BACKUP_ALERT_TO=you@example.com
BACKUP_ALERT_LOCALE=en
```

   The region is the one in the address that Backblaze shows for the bucket.

6. Test it, and send the first one:

```bash
core-mkt backup:check
core-mkt backup
core-mkt backup:list
```

`BACKUP_ALERT_TO` receives an e-mail when a backup fails or does not leave the server, at most once a day. **If the whole server stops, nobody sends this e-mail**, so look at the list from time to time. The files of the clients are not in these backups: they have [their own copy](#6-files).

**Then [keep the keys in two places and test that a backup comes back](./backups.md).** Without that, you only suppose that you have one.

**Never use the settings of a server in another installation**, such as one for tests: the backups of both would mix.

### Copying the backups by hand

The files are in `/var/lib/docker/volumes/core-mkt_backups/_data`. For example, from your computer:

```bash
mkdir -p ~/core-mkt-backups
scp 'root@erp.example.com:/var/lib/docker/volumes/core-mkt_backups/_data/*.dump' ~/core-mkt-backups/
```

These files hold the data of your clients and are not encrypted, so choose a place that encrypts them.

**Removing the stack keeps the data. Removing the volumes `core-mkt_postgres_data` and `core-mkt_backups` deletes everything.**

## Restoring a backup

On the same server, in the console of `core-mkt_operator`:

```bash
core-mkt restore core-mkt-20260131T030000.dump
```

On a new server:

1. Create the stack with the variables that you saved, instead of new ones. Or, with new ones, replace only `VAULT_KEYS` with the one that you kept.
2. Send the backup, in the terminal of the server:

```bash
docker exec -i $(docker ps -q -f name=core-mkt_operator) sh -c 'cat > /backups/old.dump' < the-backup.dump
```

   If the backup is in the storage, fill in the `BACKUP_*` variables instead and, in the console of `core-mkt_operator`, run `core-mkt backup:list` and `core-mkt fetch <name>`, which asks for the private key. It says the name for the next step.

3. Run `core-mkt restore old.dump` in the console, and point the DNS to the new server.

The restore first checks the file and the master key, and changes nothing if something is wrong. It saves what was there before, and everyone has to sign in again. A backup made by the [other installation](./install.md) also works here. If the master key is lost, add `--lost-key`, and then run `core-mkt user:reset-two-factor --domain erp.example.com --email ana@example.com` for each person who has a second factor. The passwords of the vault of accounts are gone: write each one again.

### Testing a backup on your computer

A backup only counts after a restore. This one does not touch the server or the DNS. It needs Docker, 2 GB of free memory, and ports 80 and 443 free. Tested on Linux and on a Mac with Docker Desktop.

1. Install a copy, with certificates of its own:

```bash
git clone https://github.com/adrianofreires/core-mkt.git ~/core-mkt-test
cd ~/core-mkt-test/deploy
CADDY_OPTIONS=local_certs ./core-mkt install
```

On a Mac, if it says that it does not find `docker` or its Compose plugin, open Docker Desktop, run the commands below in the same terminal, and repeat the last one above. `File exists` in the answer is not a problem.

```bash
export PATH="$PATH:/Applications/Docker.app/Contents/Resources/bin"
mkdir -p ~/.docker/cli-plugins
ln -s /Applications/Docker.app/Contents/Resources/cli-plugins/docker-{compose,buildx} ~/.docker/cli-plugins/
```

2. Check that updating to this version loses nothing. This step needs no master key, prints only the names of tables and numbers, and deletes its copy of the data at the end:

```bash
./core-mkt rehearse ~/core-mkt-backups/core-mkt-20260131T030000.dump
```

The line before the last one has to end in `0 changed or disappeared`. If it does not, do not update the server.

3. To also use the system with that data, replace, in `~/core-mkt-test/deploy/.env`, the line `VAULT_KEYS` with the one of the server, and restore:

```bash
./core-mkt restore ~/core-mkt-backups/core-mkt-20260131T030000.dump
```

4. Open a separate Chrome, in which only the domain of the agency goes to your computer. On a Mac:

```bash
open -na "Google Chrome" --args --user-data-dir=/tmp/core-mkt-test --host-resolver-rules="MAP erp.example.com 127.0.0.1" --ignore-certificate-errors https://erp.example.com
```

On Linux, run `google-chrome` with the same options. Sign in with your password and the code of the app, and look for your clients. Use this window only for the test, because it does not check certificates.

5. Close it and delete the copy, which has the data of your clients:

```bash
docker compose down --volumes
cd ~ && rm -rf ~/core-mkt-test /tmp/core-mkt-test
```

## Changing the master key

Change it when someone who should not have it may have seen it, or when whoever took care of the server leaves. The secrets stay in the database and move to the new key.

1. Make a backup and a new key:

   ```bash
   core-mkt backup
   core-mkt vault:key
   ```

2. In the variables of the stack, put the new key first in `VAULT_KEYS` and keep the old one after a comma, as in `<new>,<old>`, and choose **Update the stack**. The commands run in the console of the container `operator`. Save the new value in the password manager now, next to the old one.
3. Move the secrets:

   ```bash
   core-mkt vault:rotate
   ```

   It can stop at any moment, and nothing is lost: run it again and it goes on from where it stopped.
4. Check that the database needs only the new key:

   ```bash
   core-mkt keys
   ```

5. Only then take the old key out of `VAULT_KEYS` and update the stack again.

Keep the old key in the password manager while you keep backups from before the change: a restore of one of them needs it in `VAULT_KEYS`, after the new one. **A new key does not protect what already leaked.** Whoever has the old key and an old backup still opens the passwords of that backup, so change those passwords at the clients too.

## The vault of accounts

Each client can have a tab with the passwords that the agency keeps for them, encrypted with the master key. **It comes turned off, and turning it on is a decision of whoever answers for the server.**

In December 2026 the code of the vault went through a security review made by artificial intelligence, the same kind of tool that wrote it. The review found no critical or high flaw, and what it found of medium severity was fixed or reduced in the same version. **No specialized company reviewed it**, and a review like this one can miss what an experienced person would find. Turning the vault on means accepting that risk.

Before you turn it on:

- Keep the master key away from the server and from the backups, and copy the backups to a place that encrypts them. Whoever has a backup and the key opens every password.
- Turn on the e-mail. The owners get a warning when someone opens passwords 40 times in one hour, and each person gets one when their two-step verification is turned on or removed.
- Put the number of a version in `CORE_MKT_VERSION`, and change it when you decide to update. With `main`, the server takes whatever code is the newest each time the stack updates.

A role that opens passwords goes only to a person who already has two-step verification. Each person opens passwords at most 200 times in 24 hours.

To turn it on, add the variable `CLIENT_VAULT` with the value `true` to the stack and choose **Update the stack**. Whoever controls the server and the master key can open every password, and losing the master key loses all of them.

## The client portal

The portal is where the contacts of your clients enter, with a password of their own, to see what the agency shows them. **It comes closed**, and while it is closed every address of it answers "page not found". Open it to real clients only after a company from outside reviews the security of the system and no critical or high flaw is left.

To try it before, use the test mode: only the e-mails that you list can enter. Add these variables to the stack and update it:

```bash
CLIENT_PORTAL=test
CLIENT_PORTAL_TESTERS=test@example.com,other@example.com
```

The test e-mail has to be different from those of the team, because the same person cannot be on the team and a contact of a client. An alias of your e-mail, such as `ana+portal@example.com`, works. Then choose what clients can see in Settings, Client portal, and invite the contact on the page of the client. The invitation goes by e-mail, so the installation has to send e-mails. Whoever you take off the list leaves the portal at once. `CLIENT_PORTAL=on` opens it to everyone invited, and `off` closes it.

With the vault of accounts on too, clients can send, change, and erase the passwords of their accounts in the portal, and nobody reads one back there. Turn on **Accesses** in **Settings › Client portal**. The contact needs two-step verification to send one. The security review of the vault did not cover this part, so the same rule holds: only for tests until a company from outside reviews it.

The portal is on the address of the agency, at `/portal`. To give it an address of its own, where nothing of the team exists, point the DNS to the server and run:

```bash
core-mkt agency:portal-domain --domain erp.example.com --portal clients.example.com
```

Add the new address to both rules of Traefik too, as in [Another agency](#another-agency).

## Updating

In the stack, open **Editor**, turn on the option to pull the image again, and choose **Update the stack**. When the notes of a version say that `stack.yaml` changed, paste the new one first. The system is out for some seconds.

`CORE_MKT_VERSION=main`, the default, is the latest code that passed every test. To stay on one version, put its number there.

## Another agency

Add its domain to the two lines with `Host(...)` of the stack, as the comment there shows, and update the stack. Then create the agency in the console.

## The real address of who signs

A contract keeps the IP address of who signed it. When a proof shows an address such as `10.0.0.2`, Docker Swarm changed it before it reached Traefik, and Core MKT cannot find the real one out later. Ask whoever takes care of the stack of Traefik to publish its ports in `host` mode:

```yaml
    ports:
      - target: 443
        published: 443
        protocol: tcp
        mode: host
```

Do the same with port 80. In this mode only the servers that run Traefik answer, so the DNS has to point to one of them, and each one runs a single Traefik. Every site of the server goes offline for some seconds during this change. Then sign a test document and look at the address: the ones that are already kept do not change.

## When something goes wrong

| What you see | What to do |
|---|---|
| Portainer cannot download the image | Look at the name and the version in `CORE_MKT_VERSION`. The server needs to reach `ghcr.io` |
| `404 page not found`, in plain text | It comes from Traefik: check `DOMAIN` and `TRAEFIK_NETWORK`, and wait 30 seconds after the deploy |
| Any other 404 on every page | No agency has this domain yet: step 4 |
| The browser says the connection is not secure | Traefik has no certificate yet. Check the DNS and `TRAEFIK_RESOLVER`, and look at the log of Traefik |
| Error 502 or 503 | The application is starting, or the database is not ready. Look at the logs of `core-mkt_operator` and `core-mkt_app` |
| `password authentication failed` in the logs, all the time | The variables are not the ones of the first deploy. Put those back |
