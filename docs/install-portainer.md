# Installing Core MKT with Portainer

*[Em português](./install-portainer.pt-BR.md)*

For a server that already runs Docker Swarm, Portainer, and Traefik v3. For a clean server, use the [other guide](./install.md), which needs none of them.

## 1. Before you start

- **The server** needs 1 GB of free memory and 5 GB of free disk. It downloads the image ready, and builds nothing.
- **The domain**, such as `erp.example.com`, with an `A` record in the DNS that goes to the server. In Cloudflare, leave it as "DNS only" for the first certificate.
- **Three names from your Traefik**, which are in the labels of your other stacks: the public network, the HTTPS entry point, and the certificate resolver.
- **A password manager**, or another safe place outside the server.

## 2. Give the server access to the image

The image is private, so the server needs a token of a GitHub account that can read it. Do this before the next steps.

1. On GitHub, open [**Settings, Developer settings, Personal access tokens, Tokens (classic)**](https://github.com/settings/tokens) and create one with only `read:packages`. The other type, fine-grained, does not work with packages. Give it an expiration date, and put a reminder in your calendar some days before.
2. In Portainer, open **Registries**, **Add registry**, **Custom registry**. Use `GitHub` as the name and `ghcr.io` as the URL, turn on **Authentication**, and write your GitHub user name and the token.

**The token reads every package of that account, so keep it in the password manager.** When it expires, the system keeps running, but Portainer cannot download a new version until you put another token in the registry.

## 3. Create the passwords and keys

In the terminal of the server, with your domain. The first command asks for the token as the password, and the last one deletes it from the server:

```bash
docker login ghcr.io --username your-github-user
docker run --rm ghcr.io/adrianofreires/core-mkt-private:main-operator new-env erp.example.com
docker logout ghcr.io
```

The second command prints the variables of the stack. **Save all of them in the password manager now.** `VAULT_KEYS` matters the most: it encrypts the second factors, and after a restore without it nobody who has one can sign in.

Run this only once for each installation. The passwords go into the database on the first start, so new ones do not work with it.

## 4. Create the stack

1. In Portainer, open **Stacks**, **Add stack**, and name it `core-mkt`.
2. In **Web editor**, paste the whole [`deploy/stack.yaml`](../deploy/stack.yaml).
3. In **Environment variables**, choose **Advanced mode** and paste the variables of step 3.
4. Check `TRAEFIK_NETWORK`, `TRAEFIK_ENTRYPOINT`, and `TRAEFIK_RESOLVER`, and put your time zone in `TZ`, such as `America/New_York`.
5. Choose **Deploy the stack**.

After about a minute, the log of the service `core-mkt_operator` says `The database is ready.` The other services may restart once or twice until then.

## 5. Create the agency

In **Containers**, open the one that starts with `core-mkt_operator`, then **Console** and **Connect**. Run there:

```bash
core-mkt agency:create --name "My agency" --domain erp.example.com --owner-name "Ana" --owner-email ana@example.com --locale en --timezone America/New_York --currency USD --country US
core-mkt user:password --domain erp.example.com --email ana@example.com
```

The second command prints the owner's password. Open `https://erp.example.com`, sign in, and set up the second factor. Until then the domain answers 404.

## 6. Turn on e-mail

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

## Backups

The `core-mkt_operator` makes one a day, after 3:00 in the time zone of `TZ`, and keeps the last 14. It also makes one before each new version changes the database. In its console, `core-mkt backup` makes one now and `core-mkt backups` lists them.

**A backup that stays only on the server is lost together with it.** The files are in `/var/lib/docker/volumes/core-mkt_backups/_data`. Copy them to another place, for example from your computer:

```bash
mkdir -p ~/core-mkt-backups
scp 'root@erp.example.com:/var/lib/docker/volumes/core-mkt_backups/_data/*.dump' ~/core-mkt-backups/
```

They hold the data of your clients and are not encrypted, so choose a place that encrypts them. Nobody warns you when a backup fails: look at the list from time to time.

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

3. Run `core-mkt restore old.dump` in the console, and point the DNS to the new server.

The restore first checks the file and the master key, and changes nothing if something is wrong. It saves what was there before, and everyone has to sign in again. A backup made by the [other installation](./install.md) also works here. If the master key is lost, add `--lost-key`, and then run `core-mkt user:reset-two-factor --domain erp.example.com --email ana@example.com` for each person who has a second factor.

### Testing a backup on your computer

A backup only counts after a restore. This one does not touch the server or the DNS. It needs Docker, 2 GB of free memory, and ports 80 and 443 free. Tested on Linux and on a Mac with Docker Desktop.

1. Install a copy, with certificates of its own:

```bash
# GitHub asks for a user and a token of an account that can read the repository.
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

2. In `~/core-mkt-test/deploy/.env`, replace the line `VAULT_KEYS` with the one of the server, and restore:

```bash
./core-mkt restore ~/core-mkt-backups/core-mkt-20260131T030000.dump
```

3. Open a separate Chrome, in which only the domain of the agency goes to your computer. On a Mac:

```bash
open -na "Google Chrome" --args --user-data-dir=/tmp/core-mkt-test --host-resolver-rules="MAP erp.example.com 127.0.0.1" --ignore-certificate-errors https://erp.example.com
```

On Linux, run `google-chrome` with the same options. Sign in with your password and the code of the app, and look for your clients. Use this window only for the test, because it does not check certificates.

4. Close it and delete the copy, which has the data of your clients:

```bash
docker compose down --volumes
cd ~ && rm -rf ~/core-mkt-test /tmp/core-mkt-test
```

## Updating

In the stack, open **Editor**, turn on the option to pull the image again, and choose **Update the stack**. When the notes of a version say that `stack.yaml` changed, paste the new one first. The system is out for some seconds.

`CORE_MKT_VERSION=main`, the default, is the latest code that passed every test. To stay on one version, put its number there.

### When the stack still uses the public image

Installations from before this change download `ghcr.io/adrianofreires/core-mkt`, which gets no new versions. The data stays where it is:

1. Do step 2 of this guide.
2. In the stack, open **Editor**, add the variable `CORE_MKT_IMAGE=ghcr.io/adrianofreires/core-mkt-private`, turn on the option to pull the image again, and choose **Update the stack**. If `CORE_MKT_VERSION` has a number, change it to `main`, because the private package has only the versions from after the change.
3. In the log of `core-mkt_operator`, wait for `The database is ready.` and open the system.

To go back, delete the variable and update the stack. This only works while no newer version changed the database, and `core-mkt_operator` makes a backup before each one.

## Another agency

Add its domain to the two lines with `Host(...)` of the stack, as the comment there shows, and update the stack. Then create the agency in the console.

## When something goes wrong

| What you see | What to do |
|---|---|
| Portainer cannot download the image, with `denied` or `unauthorized` | The token of the registry is wrong, expired, or has no `read:packages`: step 2 |
| Portainer cannot download the image, with `not found` | Look at `CORE_MKT_IMAGE` and `CORE_MKT_VERSION`. The server needs to reach `ghcr.io` |
| `404 page not found`, in plain text | It comes from Traefik: check `DOMAIN` and `TRAEFIK_NETWORK`, and wait 30 seconds after the deploy |
| Any other 404 on every page | No agency has this domain yet: step 5 |
| The browser says the connection is not secure | Traefik has no certificate yet. Check the DNS and `TRAEFIK_RESOLVER`, and look at the log of Traefik |
| Error 502 or 503 | The application is starting, or the database is not ready. Look at the logs of `core-mkt_operator` and `core-mkt_app` |
| `password authentication failed` in the logs, all the time | The variables are not the ones of the first deploy. Put those back |
